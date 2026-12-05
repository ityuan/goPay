package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ityuan/goPay/pkg/storageconfig"
)

func TestStorageMonitorDisabledIsNotAnOutage(t *testing.T) {
	for _, tc := range []struct {
		state string
		code  int
	}{{"DISABLED", 200}, {"READY", 200}, {"UNAVAILABLE", 503}, {"PENDING", 503}} {
		state.Store(storageconfig.Status{State: tc.state, CheckedAt: time.Now(), IntervalSeconds: 300})
		w := httptest.NewRecorder()
		metrics().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		if w.Code != tc.code {
			t.Fatalf("%s: %d", tc.state, w.Code)
		}
	}
	state.Store(storageconfig.Status{State: "DISABLED", CheckedAt: time.Now(), IntervalSeconds: 300})
	w := httptest.NewRecorder()
	metrics().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if !strings.Contains(w.Body.String(), "gopay_evidence_s3_disabled 1") {
		t.Fatal("disabled metric missing")
	}
}
