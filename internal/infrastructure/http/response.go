package httpapi

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/clearml/clearml-server/internal/model"
)

type envelope struct {
	Meta responseMeta `json:"meta"`
	Data any          `json:"data"`
}

type responseMeta struct {
	ID            string         `json:"id"`
	Trx           string         `json:"trx"`
	Endpoint      endpointMeta   `json:"endpoint"`
	ResultCode    int            `json:"result_code"`
	ResultSubcode int            `json:"result_subcode"`
	ResultMsg     string         `json:"result_msg"`
	ErrorStack    any            `json:"error_stack"`
	ErrorData     map[string]any `json:"error_data"`
}

type endpointMeta struct {
	Name             string `json:"name"`
	RequestedVersion any    `json:"requested_version"`
	ActualVersion    any    `json:"actual_version"`
}

type legacyVersion float64

func (v legacyVersion) MarshalJSON() ([]byte, error) {
	s := strconv.FormatFloat(float64(v), 'f', -1, 64)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return []byte(s), nil
}

func writeResponse(w http.ResponseWriter, req *model.Request, resp *model.Response) {
	if resp == nil {
		resp = model.Error(http.StatusInternalServerError, 0, "empty response", nil)
	}
	if resp.Code == 0 {
		resp.Code = http.StatusOK
	}
	if resp.Message == "" {
		resp.Message = "OK"
	}
	if resp.Headers != nil {
		for key, values := range resp.Headers {
			for _, value := range values {
				w.Header().Add(key, value)
			}
		}
	}
	for _, cookie := range resp.Cookies {
		http.SetCookie(w, cookie)
	}
	w.Header().Set("Server", "clearml")

	if len(resp.RawData) > 0 && resp.Code < 300 {
		contentType := resp.ContentType
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(resp.Code)
		_, _ = w.Write(resp.RawData)
		return
	}

	id := randomID()
	trx := id
	requested := model.Version{Major: 1}
	endpointName := ""
	var actual model.Version
	if req != nil {
		endpointName = req.EndpointName
		requested = req.RequestedVersion
		actual = req.ActualVersion
		if value := req.Headers.Get("X-Clearml-Trx"); value != "" {
			trx = value
		} else if value := req.Headers.Get("X-Trains-Trx"); value != "" {
			trx = value
		}
	}

	data := resp.Data
	if data == nil {
		data = map[string]any{}
	}
	errorData := map[string]any{}

	body := envelope{
		Meta: responseMeta{
			ID:  id,
			Trx: trx,
			Endpoint: endpointMeta{
				Name:             endpointName,
				RequestedVersion: versionValue(requested, requested),
				ActualVersion:    versionValue(actual, requested),
			},
			ResultCode:    resp.Code,
			ResultSubcode: resp.Subcode,
			ResultMsg:     sentenceCase(resp.Message),
			ErrorStack:    nil,
			ErrorData:     errorData,
		},
		Data: data,
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.Code)
	bp := responseBuffers.Get().(*[]byte)
	out, err := appendEnvelope((*bp)[:0], &body)
	if err == nil {
		// Like json.Encoder, a value that cannot be encoded leaves the body empty.
		out = append(out, '\n')
		_, _ = w.Write(out)
	}
	// Judge the size after the trailing newline: append may have grown the slice past the cap.
	if cap(out) <= maxPooledResponse {
		*bp = out[:0]
		responseBuffers.Put(bp)
	}
}

const maxPooledResponse = 4 << 20

var responseBuffers = sync.Pool{New: func() any { b := make([]byte, 0, 16<<10); return &b }}

// appendEnvelope writes the envelope with the field order and tags of the struct definitions above.
func appendEnvelope(dst []byte, e *envelope) ([]byte, error) {
	m := &e.Meta
	dst = append(dst, `{"meta":{"id":`...)
	dst = appendString(dst, m.ID)
	dst = append(dst, `,"trx":`...)
	dst = appendString(dst, m.Trx)
	dst = append(dst, `,"endpoint":{"name":`...)
	dst = appendString(dst, m.Endpoint.Name)
	var err error
	dst = append(dst, `,"requested_version":`...)
	if dst, err = appendJSON(dst, m.Endpoint.RequestedVersion); err != nil {
		return dst, err
	}
	dst = append(dst, `,"actual_version":`...)
	if dst, err = appendJSON(dst, m.Endpoint.ActualVersion); err != nil {
		return dst, err
	}
	dst = append(dst, `},"result_code":`...)
	dst = strconv.AppendInt(dst, int64(m.ResultCode), 10)
	dst = append(dst, `,"result_subcode":`...)
	dst = strconv.AppendInt(dst, int64(m.ResultSubcode), 10)
	dst = append(dst, `,"result_msg":`...)
	dst = appendString(dst, m.ResultMsg)
	dst = append(dst, `,"error_stack":`...)
	if dst, err = appendJSON(dst, m.ErrorStack); err != nil {
		return dst, err
	}
	dst = append(dst, `,"error_data":`...)
	if dst, err = appendMap(dst, m.ErrorData); err != nil {
		return dst, err
	}
	dst = append(dst, `},"data":`...)
	if dst, err = appendJSON(dst, e.Data); err != nil {
		return dst, err
	}
	return append(dst, '}'), nil
}

func versionValue(version, requested model.Version) any {
	if version.IsZero() {
		return nil
	}
	if requested.Compare(model.Version{Major: 2, Minor: 1}) < 0 {
		value, err := strconv.ParseFloat(version.String(), 64)
		if err != nil {
			return version.String()
		}
		return legacyVersion(value)
	}
	return version.String()
}

func randomID() string {
	var data [16]byte
	if _, err := rand.Read(data[:]); err != nil {
		return "00000000000000000000000000000000"
	}
	return hex.EncodeToString(data[:])
}

// sentenceCase mirrors the Python error catalog generator, which capitalizes
// the first letter of every default error message.
func sentenceCase(s string) string {
	// The Python reference leaks this NameError verbatim; it is not an error
	// catalog message and must stay lowercase.
	if strings.HasPrefix(s, "name 'OrderedDict'") {
		return s
	}
	runes := []rune(s)
	if len(runes) == 0 {
		return s
	}
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}
