package channel

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/ityuan/goPay/pkg/payment/contract"
	"github.com/ityuan/goPay/pkg/payment/plugins/alipay"
	"github.com/ityuan/goPay/pkg/payment/provider"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"github.com/ityuan/goPay/pkg/secret"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type transferTestTransport func(*http.Request) (*http.Response, error)

func (f transferTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func transferChannelTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("GOPAY_TEST_ADMIN_DSN")
	if dsn == "" {
		t.Skip("disposable MySQL required")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	root, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	name := "ci_channel_transfer_" + strconv.FormatInt(time.Now().UnixNano(), 10)
	if _, err = root.Exec("CREATE DATABASE " + name + " CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = root.Exec("DROP DATABASE " + name) })
	for _, table := range []string{"payment_method", "payment_channel", "channel_group", "channel_group_item", "merchant_payment_config", "channel_provider_trust_key", "channel_transfer_execution"} {
		if _, err = root.Exec("CREATE TABLE " + name + "." + table + " LIKE mpay_channel." + table); err != nil {
			t.Fatal(err)
		}
	}
	dbCfg := cfg.Clone()
	dbCfg.DBName = name
	dbCfg.ParseTime = true
	dbCfg.Loc = time.UTC
	db, err := sql.Open("mysql", dbCfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func transferChannelSystem(t *testing.T, enabled bool) rpcwire.Client {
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
		return []map[string]any{{"key": "transfer.enabled", "value": enabled}}, nil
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

func TestTransferChannelReserveCreateAndQueryAreIdempotent(t *testing.T) {
	db := transferChannelTestDB(t)
	key := []byte("0123456789abcdef0123456789abcdef")
	merchantKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	providerKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	privatePEM := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(merchantKey)}))
	publicPEM := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(&providerKey.PublicKey)}))
	configRaw, err := json.Marshal(map[string]string{
		"app_id": "ci_transfer_app", "seller_id": "ci_transfer_seller",
		"private_key": privatePEM, "alipay_public_key": publicPEM,
		"transfer_scene_name": "佣金报酬",
	})
	if err != nil {
		t.Fatal(err)
	}
	configCipher, err := secret.Seal(key, configRaw, []byte("CI_TRANSFER_CH:alipay_api"))
	if err != nil {
		t.Fatal(err)
	}
	limit := `{"daily_limit":{"enabled":true,"max_amount":100000}}`
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{"INSERT INTO payment_method(id,code,name,status) VALUES(1,'alipay','Alipay',1)", nil},
		{"INSERT INTO payment_channel(id,channel_code,channel_name,payment_method_id,plugin_code,plugin_config,trade_limit,status) VALUES(1,'CI_TRANSFER_CH','CI transfer channel',1,'alipay_api',JSON_OBJECT('cipher',?),?,1)", []any{configCipher, limit}},
		{"INSERT INTO channel_group(id,name,payment_method_id,strategy,fixed_channel_id,status) VALUES(1,'CI transfer group',1,'FIXED',1,1)", nil},
		{"INSERT INTO channel_group_item(group_id,channel_id,weight,sort_order) VALUES(1,1,1,1)", nil},
		{"INSERT INTO merchant_payment_config(merchant_id,payment_method_id,channel_group_id,fee_bp,status) VALUES(77,1,1,0,1)", nil},
	} {
		if _, err := db.Exec(q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	previous := plugins[0].Implemented
	plugins[0].Implemented = true
	t.Cleanup(func() { plugins[0].Implemented = previous })
	var httpCalls atomic.Int32
	transport := transferTestTransport(func(req *http.Request) (*http.Response, error) {
		httpCalls.Add(1)
		body, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		values, err := url.ParseQuery(string(body))
		if err != nil {
			return nil, err
		}
		if req.URL.Host != "openapi.alipay.com" {
			t.Fatalf("unexpected provider host %s", req.URL.Host)
		}
		params := map[string]string{}
		for k, v := range values {
			if len(v) != 1 {
				t.Fatalf("duplicate request parameter %s", k)
			}
			params[k] = v[0]
		}
		if err = provider.VerifyRSA2(&merchantKey.PublicKey, []byte(alipay.Canonical(params, false)), params["sign"]); err != nil {
			return nil, err
		}
		var response []byte
		switch values.Get("method") {
		case "alipay.fund.trans.uni.transfer":
			var request struct {
				OutBizNo string `json:"out_biz_no"`
			}
			if err = json.Unmarshal([]byte(values.Get("biz_content")), &request); err != nil {
				return nil, err
			}
			response, err = json.Marshal(map[string]string{"out_biz_no": request.OutBizNo, "order_id": "ALI_TRANSFER_001", "code": "10000", "status": "SUCCESS", "trans_date": "2026-12-04 09:00:00"})
		case "alipay.fund.trans.common.query":
			var request struct {
				OutBizNo string `json:"out_biz_no"`
			}
			if err = json.Unmarshal([]byte(values.Get("biz_content")), &request); err != nil {
				return nil, err
			}
			response, err = json.Marshal(map[string]string{"out_biz_no": request.OutBizNo, "order_id": "ALI_TRANSFER_001", "code": "10000", "status": "SUCCESS", "trans_amount": "12.34", "pay_date": "2026-12-04 09:00:00"})
		default:
			t.Fatalf("unexpected Alipay method %s", values.Get("method"))
		}
		if err != nil {
			return nil, err
		}
		signature, err := provider.SignRSA2(providerKey, response)
		if err != nil {
			return nil, err
		}
		methodKey := strings.ReplaceAll(values.Get("method"), ".", "_") + "_response"
		signatureJSON, err := json.Marshal(signature)
		if err != nil {
			return nil, err
		}
		envelope, err := json.Marshal(map[string]json.RawMessage{methodKey: json.RawMessage(response), "sign": signatureJSON})
		if err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(envelope)), Request: req}, nil
	})
	s := Service{DB: db, Key: key, System: transferChannelSystem(t, true), testTransport: transport}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	request := []byte(`{"transfer_no":"T_CHANNEL_001","merchant_id":77,"channel_id":1,"amount":1234,"currency":"CNY","provider_code":"alipay","account_type":"ALIPAY_LOGONID","account":"payee@example.com","account_name":"张三","reason":"佣金结算"}`)
	res, err := s.Execute(ctx, rpcwire.Command{Action: "transfer.reserve", Body: request})
	if err != nil {
		t.Fatal(err)
	}
	if res.(map[string]string)["status"] != "RESERVED" {
		t.Fatalf("unexpected reserve response: %#v", res)
	}
	res, err = s.Execute(ctx, rpcwire.Command{Action: "transfer.reserve", Body: request})
	if err != nil || res.(map[string]string)["status"] != "RESERVED" {
		t.Fatalf("same snapshot retry must be idempotent: %#v %v", res, err)
	}
	conflict := bytes.Replace(request, []byte(`"amount":1234`), []byte(`"amount":1235`), 1)
	if _, err = s.Execute(ctx, rpcwire.Command{Action: "transfer.reserve", Body: conflict}); status.Code(err) != codes.AlreadyExists {
		t.Fatalf("changed immutable snapshot accepted: %v", err)
	}
	created, err := s.Execute(ctx, rpcwire.Command{Action: "transfer.create", Body: []byte(`{"transfer_no":"T_CHANNEL_001"}`)})
	if err != nil {
		t.Fatalf("create transfer provider call: %v (provider requests=%d)", err, httpCalls.Load())
	}
	fact := created.(contract.TransferResult)
	if fact.Status != contract.TransferSuccess || fact.ProviderTransferNo != "ALI_TRANSFER_001" {
		t.Fatalf("unexpected provider create fact: %+v", fact)
	}
	if _, err = s.Execute(ctx, rpcwire.Command{Action: "transfer.create", Body: []byte(`{"transfer_no":"T_CHANNEL_001"}`)}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("second create must be fenced: %v", err)
	}
	queried, err := s.Execute(ctx, rpcwire.Command{Action: "transfer.query", Body: []byte(`{"transfer_no":"T_CHANNEL_001"}`)})
	if err != nil {
		t.Fatal(err)
	}
	if queried.(contract.TransferResult).Status != contract.TransferSuccess {
		t.Fatalf("unexpected query result: %#v", queried)
	}
	if httpCalls.Load() != 2 {
		t.Fatalf("expected one create and one query, got %d provider requests", httpCalls.Load())
	}
	var started int
	if err = db.QueryRowContext(ctx, "SELECT dispatch_started FROM channel_transfer_execution WHERE transfer_no='T_CHANNEL_001'").Scan(&started); err != nil || started != 1 {
		t.Fatalf("dispatch marker not persisted: %d %v", started, err)
	}
}

func TestTransferChannelReserveFailsClosedWithoutAuthorizedChannel(t *testing.T) {
	db := transferChannelTestDB(t)
	key := []byte("0123456789abcdef0123456789abcdef")
	previous := plugins[0].Implemented
	plugins[0].Implemented = true
	t.Cleanup(func() { plugins[0].Implemented = previous })
	s := Service{DB: db, Key: key, System: transferChannelSystem(t, true)}
	_, err := s.Execute(context.Background(), rpcwire.Command{Action: "transfer.reserve", Body: []byte(`{
		"transfer_no":"T_CHANNEL_DENIED","merchant_id":77,"channel_id":999,
		"amount":1234,"currency":"CNY","provider_code":"alipay",
		"account_type":"ALIPAY_LOGONID","account":"payee@example.com",
		"account_name":"张三","reason":"test"
	}`)})
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("unauthorized channel must be rejected before snapshot creation: %v", err)
	}
}
