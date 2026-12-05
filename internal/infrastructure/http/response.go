package httpapi

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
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
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(body)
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
