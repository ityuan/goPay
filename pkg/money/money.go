// Package money provides exact minor-unit conversion for CNY display.
package money

import (
	"errors"
	"strconv"
	"strings"
)

func ParseYuan(s string) (int64, error) {
	parts := strings.Split(s, ".")
	if len(parts) > 2 || len(parts[0]) == 0 {
		return 0, errors.New("invalid amount")
	}
	for _, p := range parts {
		if p == "" {
			return 0, errors.New("invalid amount")
		}
		for _, c := range p {
			if c < '0' || c > '9' {
				return 0, errors.New("invalid amount")
			}
		}
	}
	fraction := "00"
	if len(parts) == 2 {
		if len(parts[1]) > 2 {
			return 0, errors.New("too many decimal places")
		}
		fraction = parts[1]
		if len(fraction) == 1 {
			fraction += "0"
		}
	}
	return strconv.ParseInt(parts[0]+fraction, 10, 64)
}
