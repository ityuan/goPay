package provider

import (
	"context"
	"errors"
	"io"
	"net/http"
	"regexp"
	"time"

	"github.com/ityuan/goPay/pkg/payment/contract"
)

var payNo = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

func ValidOrder(o contract.ScanOrder) bool {
	return payNo.MatchString(o.PayNo) && o.Amount > 0 && o.Currency == "CNY"
}

func Do(ctx context.Context, transport http.RoundTripper, method, url string, headers http.Header, body io.Reader) (int, http.Header, []byte, error) {
	c := http.Client{Transport: transport, Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, e := http.NewRequestWithContext(ctx, method, url, body)
	if e != nil {
		return 0, nil, nil, e
	}
	req.Header = headers.Clone()
	resp, e := c.Do(req)
	if e != nil {
		return 0, nil, nil, e
	}
	defer resp.Body.Close()
	b, e := io.ReadAll(io.LimitReader(resp.Body, 1<<20+1))
	if e != nil {
		return 0, nil, nil, e
	}
	if len(b) > 1<<20 {
		return 0, nil, nil, errors.New("provider response too large")
	}
	return resp.StatusCode, resp.Header, b, nil
}
