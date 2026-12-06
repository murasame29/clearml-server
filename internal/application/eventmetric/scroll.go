package eventmetric

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"hash"
	"strings"
)

var errInvalidScroll = errors.New("invalid scroll id")

func newHMAC(alg, key string) func() hash.Hash {
	switch alg {
	case "HS384":
		return sha512.New384
	case "HS512":
		return sha512.New
	}
	return sha256.New
}

func sign(alg, key, input string) string {
	mac := hmac.New(newHMAC(alg, key), []byte(key))
	mac.Write([]byte(input))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// encodeScrollID builds a HS256 JWT compatible with the scroll ids issued by the Python server.
func encodeScrollID(key string, payload obj) (string, error) {
	header, err := json.Marshal(obj{"typ": "JWT", "alg": "HS256"})
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	input := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(body)
	return input + "." + sign("HS256", key, input), nil
}

// decodeScrollID verifies the JWT signature and returns the payload.
func decodeScrollID(key, token string) (obj, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errInvalidScroll
	}
	rawHeader, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, errInvalidScroll
	}
	var header obj
	if err := json.Unmarshal(rawHeader, &header); err != nil {
		return nil, errInvalidScroll
	}
	alg := asString(header["alg"])
	switch alg {
	case "HS256", "HS384", "HS512":
	default:
		return nil, errInvalidScroll
	}
	expected := sign(alg, key, parts[0]+"."+parts[1])
	if !hmac.Equal([]byte(expected), []byte(parts[2])) {
		return nil, errInvalidScroll
	}
	rawBody, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, errInvalidScroll
	}
	decoder := json.NewDecoder(bytes.NewReader(rawBody))
	decoder.UseNumber()
	var payload obj
	if err := decoder.Decode(&payload); err != nil || payload == nil {
		return nil, errInvalidScroll
	}
	return payload, nil
}

func metricVariantsToStruct(mv MetricVariants) []any {
	out := make([]any, 0, len(mv))
	for _, item := range mv {
		variants := item.Variants
		if variants == nil {
			variants = []string{}
		}
		out = append(out, obj{"metric": item.Metric, "variants": variants})
	}
	return out
}

func metricVariantsFromStruct(v any) MetricVariants {
	var out MetricVariants
	for _, item := range asSlice(v) {
		m := asMap(item)
		if m == nil {
			continue
		}
		mv := MetricVariant{Metric: asString(m["metric"])}
		for _, variant := range asSlice(m["variants"]) {
			mv.Variants = append(mv.Variants, asString(variant))
		}
		out = append(out, mv)
	}
	return out
}
