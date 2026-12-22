package toolbox

import (
	"encoding/base64"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// stripBase64Space removes whitespace/newlines pasted along with Base64 text.
func stripBase64Space(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

// encodeBase64 encodes text as standard Base64 with padding.
func encodeBase64(text string) string {
	return base64.StdEncoding.EncodeToString([]byte(text))
}

// decodeBase64 decodes standard Base64, tolerating whitespace and missing
// trailing padding. The decoded bytes must be valid UTF-8 text.
func decodeBase64(text string) (string, error) {
	s := stripBase64Space(text)
	if s == "" {
		return "", errors.New("内容为空")
	}
	if rem := len(s) % 4; rem != 0 {
		if rem == 1 {
			return "", errors.New("不是有效的 Base64 内容")
		}
		s += strings.Repeat("=", 4-rem)
	}
	data, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return "", errors.New("不是有效的 Base64 内容")
	}
	if !utf8.Valid(data) {
		return "", errors.New("解码结果不是有效的 UTF-8 文本")
	}
	return string(data), nil
}

// decodeVariant decodes the variant: remove trailing '=', move the last
// two characters to the front, then decode as normal Base64.
func decodeVariant(text string) (string, error) {
	s := stripBase64Space(text)
	s = strings.TrimRight(s, "=")
	if len(s) < 2 {
		return "", errors.New("内容太短，无法变体解码")
	}
	s = s[len(s)-2:] + s[:len(s)-2]
	return decodeBase64(s)
}
