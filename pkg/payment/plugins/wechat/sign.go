package wechat

import (
	"crypto/rsa"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ityuan/goPay/pkg/payment/provider"
)

func RequestMessage(method, requestURI, timestamp, nonce string, body []byte) []byte {
	return []byte(method + "\n" + requestURI + "\n" + timestamp + "\n" + nonce + "\n" + string(body) + "\n")
}

func SignRequest(key *rsa.PrivateKey, mchID, serial, method, requestURI, nonce string, now time.Time, body []byte) (string, error) {
	if !strings.HasPrefix(requestURI, "/") || strings.HasPrefix(requestURI, "//") {
		return "", errors.New("relative request URI required")
	}
	for _, s := range []string{mchID, serial, nonce, method, requestURI} {
		if s == "" || strings.ContainsAny(s, "\"\\\r\n") {
			return "", errors.New("invalid signing field")
		}
	}
	timestamp := strconv.FormatInt(now.Unix(), 10)
	sig, e := provider.SignRSA2(key, RequestMessage(method, requestURI, timestamp, nonce, body))
	if e != nil {
		return "", e
	}
	return fmt.Sprintf("WECHATPAY2-SHA256-RSA2048 mchid=\"%s\",nonce_str=\"%s\",timestamp=\"%s\",serial_no=\"%s\",signature=\"%s\"", mchID, nonce, timestamp, serial, sig), nil
}

// The application must select the trusted public key using the provider
// serial/public-key ID before invoking this function.
func VerifyMessage(key *rsa.PublicKey, timestamp, nonce, signature string, body []byte, now time.Time) error {
	t, e := strconv.ParseInt(timestamp, 10, 64)
	if e != nil {
		return e
	}
	delta := now.Unix() - t
	if delta > 300 || delta < -300 || nonce == "" || strings.ContainsAny(nonce, "\r\n") {
		return errors.New("invalid message timestamp or nonce")
	}
	return provider.VerifyRSA2(key, []byte(timestamp+"\n"+nonce+"\n"+string(body)+"\n"), signature)
}
