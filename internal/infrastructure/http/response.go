package httpapi

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"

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
	return []byte(strconv.FormatFloat(float64(v), 'f', 1, 64)), nil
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
	errorData := resp.ErrorData
	if errorData == nil {
		errorData = map[string]any{}
	}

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
			ResultMsg:     resp.Message,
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
		return legacyVersion(float64(version.Major) + float64(version.Minor)/100)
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
