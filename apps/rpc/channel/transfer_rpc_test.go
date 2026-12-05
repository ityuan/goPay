package channel

import (
	"context"
	"net"
	"sync/atomic"
	"testing"

	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func transferRPCSystem(t *testing.T, value any, calls *atomic.Int32) rpcwire.Client {
	t.Helper()
	key := []byte("0123456789abcdef0123456789abcdef")
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := rpcwire.NewServer(key, func(_ context.Context, c rpcwire.Command) (any, error) {
		if c.Action != "config.list" {
			t.Fatalf("unexpected system action %q", c.Action)
		}
		calls.Add(1)
		return []map[string]any{{"key": "transfer.enabled", "value": value}}, nil
	})
	go func() { _ = server.Serve(listener) }()
	client, err := rpcwire.Dial(listener.Addr().String(), key)
	if err != nil {
		server.Stop()
		_ = listener.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Stop(); _ = client.Conn.Close(); _ = listener.Close() })
	return client
}

func TestTransferRPCValidatesSnapshotBeforeFeatureFlagLookup(t *testing.T) {
	var calls atomic.Int32
	s := Service{System: transferRPCSystem(t, false, &calls)}
	_, err := s.Execute(context.Background(), rpcwire.Command{Action: "transfer.reserve", Body: []byte(`{
		"transfer_no":"T_RPC_001","merchant_id":1,"channel_id":2,"amount":100,
		"currency":"CNY","provider_code":"alipay","account_type":"ALIPAY_LOGONID",
		"account":"","account_name":"Payee","reason":"test"
	}`)})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("missing beneficiary account must be invalid argument, got %v", err)
	}
	if calls.Load() != 0 {
		t.Fatalf("invalid request reached feature flag service %d times", calls.Load())
	}
}

func TestTransferRPCFailsClosedWhenFeatureFlagDisabled(t *testing.T) {
	var calls atomic.Int32
	s := Service{System: transferRPCSystem(t, false, &calls)}
	_, err := s.Execute(context.Background(), rpcwire.Command{Action: "transfer.reserve", Body: []byte(`{
		"transfer_no":"T_RPC_002","merchant_id":1,"channel_id":2,"amount":100,
		"currency":"CNY","provider_code":"alipay","account_type":"ALIPAY_LOGONID",
		"account":"payee@example.com","account_name":"Payee","reason":"test"
	}`)})
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("disabled transfer execution must fail closed, got %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected exactly one feature flag lookup, got %d", calls.Load())
	}
}

func TestTransferRPCManagementListenerCannotDispatchExecution(t *testing.T) {
	s := Service{}
	_, err := s.Handle(context.Background(), rpcwire.Command{Action: "transfer.reserve", Body: []byte(`{}`)})
	if status.Code(err) != codes.Unimplemented {
		t.Fatalf("management listener exposed transfer execution: %v", err)
	}
}

func TestTransferRPCRejectsMalformedTransferNumbersBeforeDatabaseAccess(t *testing.T) {
	s := Service{}
	for _, action := range []string{"transfer.create", "transfer.query"} {
		_, err := s.Execute(context.Background(), rpcwire.Command{Action: action, Body: []byte(`{"transfer_no":"../other-transfer"}`)})
		if status.Code(err) != codes.InvalidArgument {
			t.Errorf("%s accepted malformed transfer number: %v", action, err)
		}
	}
}

func TestTransferRPCRejectsMalformedFeatureFlag(t *testing.T) {
	var calls atomic.Int32
	s := Service{System: transferRPCSystem(t, "not-a-boolean", &calls)}
	_, err := s.Execute(context.Background(), rpcwire.Command{Action: "transfer.reserve", Body: []byte(`{
		"transfer_no":"T_RPC_003","merchant_id":1,"channel_id":2,"amount":100,
		"currency":"CNY","provider_code":"alipay","account_type":"ALIPAY_LOGONID",
		"account":"payee@example.com","account_name":"Payee","reason":"test"
	}`)})
	if err == nil {
		t.Fatal("malformed feature flag must not be treated as enabled")
	}
	if calls.Load() != 1 {
		t.Fatalf("expected one config lookup, got %d", calls.Load())
	}
}

func TestTransferCreateFailsClosedWhenFeatureFlagDisabled(t *testing.T) {
	var calls atomic.Int32
	s := Service{System: transferRPCSystem(t, false, &calls)}
	_, err := s.Execute(context.Background(), rpcwire.Command{Action: "transfer.create", Body: []byte(`{"transfer_no":"T_RPC_DISABLED_CREATE"}`)})
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("create must be blocked by disabled feature flag before provider access, got %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected one feature flag lookup, got %d", calls.Load())
	}
}
