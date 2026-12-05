package trade

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/ityuan/goPay/pkg/auth"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"github.com/ityuan/goPay/pkg/secret"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type CreatePayment struct {
	MerchantOrderNo string `json:"merchant_order_no"`
	Subject         string `json:"subject"`
	Amount          int64  `json:"amount"`
	Currency        string `json:"currency"`
	PaymentMethod   string `json:"payment_method"`
	PaymentScene    string `json:"payment_scene"`
	PayerOpenID     string `json:"payer_openid,omitempty"`
	PayerClientIP   string `json:"payer_client_ip,omitempty"`
	NotifyURL       string `json:"notify_url"`
	ReturnURL       string `json:"return_url"`
	ExpireSeconds   int    `json:"expire_seconds"`
}
type CreateRequest struct {
	MerchantID     uint64        `json:"merchant_id"`
	IdempotencyKey string        `json:"idempotency_key"`
	Payment        CreatePayment `json:"payment"`
	ClientIP       string        `json:"client_ip,omitempty"`
}
type PaymentView struct {
	OrderNo          string    `json:"order_no"`
	MerchantOrderNo  string    `json:"merchant_order_no"`
	Subject          string    `json:"subject"`
	Amount           int64     `json:"amount"`
	Currency         string    `json:"currency"`
	Method           string    `json:"payment_method"`
	PaymentScene     string    `json:"payment_scene"`
	PayerReady       bool      `json:"payer_ready"`
	H5Ready          bool      `json:"h5_ready"`
	Status           string    `json:"status"`
	ExpiresAt        time.Time `json:"expires_at"`
	PaymentNo        string    `json:"payment_no,omitempty"`
	PresentationType string    `json:"presentation_type,omitempty"`
	Presentation     string    `json:"presentation,omitempty"`
}

var (
	orderCode = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
	idemCode  = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)
)

func validHTTPS(raw string) bool {
	if len(raw) > 2048 || strings.ContainsAny(raw, "\r\n") {
		return false
	}
	u, e := url.Parse(raw)
	return e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Fragment == ""
}

func (r CreateRequest) validate() error {
	p := r.Payment
	if r.MerchantID == 0 || !idemCode.MatchString(r.IdempotencyKey) || !orderCode.MatchString(p.MerchantOrderNo) || strings.TrimSpace(p.Subject) == "" || len(p.Subject) > 128 || p.Amount <= 0 || p.Amount > 9007199254740991 || p.Currency != "CNY" || !orderCode.MatchString(p.PaymentMethod) || len(p.PaymentMethod) > 64 || !validHTTPS(p.NotifyURL) || p.ReturnURL != "" && !validHTTPS(p.ReturnURL) || (p.ExpireSeconds != 0 && p.ExpireSeconds < 60) || p.ExpireSeconds > 86400 {
		return rpcwire.Bad("invalid payment request")
	}
	scene := p.PaymentScene
	if scene == "" {
		scene = "NATIVE"
	}
	if scene != "NATIVE" && scene != "APP" && scene != "H5" && scene != "JSAPI" {
		return rpcwire.Bad("invalid payment scene")
	}
	if p.PaymentMethod == "cashier" && scene != "NATIVE" || p.PaymentMethod != "alipay" && p.PaymentMethod != "wechat" && p.PaymentMethod != "cashier" {
		return rpcwire.Bad("payment method and scene mismatch")
	}
	if p.PaymentMethod == "alipay" && scene == "JSAPI" {
		return rpcwire.Bad("Alipay JSAPI is not supported")
	}
	if scene == "JSAPI" && (p.PaymentMethod != "wechat" || !wechatOpenIDPattern.MatchString(p.PayerOpenID)) {
		return rpcwire.Bad("WeChat JSAPI requires a valid payer openid")
	}
	if scene != "JSAPI" && p.PayerOpenID != "" {
		return rpcwire.Bad("payer openid is only accepted for WeChat JSAPI")
	}
	if scene == "H5" && (p.ReturnURL == "" || p.PayerClientIP == "") {
		return rpcwire.Bad("H5 payment requires return url and payer client IP")
	}
	if scene == "H5" {
		ip, err := netip.ParseAddr(p.PayerClientIP)
		if err != nil || ip.Zone() != "" {
			return rpcwire.Bad("invalid payer client IP")
		}
	}
	return nil
}

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func view(ctx context.Context, q queryer, mid uint64, no string) (PaymentView, error) {
	var v PaymentView
	e := q.QueryRowContext(ctx, `SELECT b.biz_no,b.merchant_order_no,r.subject,b.amount,b.currency,r.payment_method,r.payment_scene,(r.payer_openid<>''),(r.return_url<>''),b.status,r.expires_at,COALESCE(p.pay_no,''),
 CASE WHEN p.status='PAYING' AND r.expires_at>UTC_TIMESTAMP(6) THEN COALESCE(t.presentation_type,'') ELSE '' END,
 CASE WHEN p.status='PAYING' AND r.expires_at>UTC_TIMESTAMP(6) THEN COALESCE(t.presentation,'') ELSE '' END
 FROM biz_order b JOIN biz_order_request r ON r.biz_no=b.biz_no
 LEFT JOIN pay_order p ON p.biz_no=b.biz_no AND p.attempt_no=(SELECT MAX(px.attempt_no) FROM pay_order px WHERE px.biz_no=b.biz_no) LEFT JOIN pay_attempt_runtime t ON t.pay_no=p.pay_no WHERE b.merchant_id=? AND b.biz_no=?`, mid, no).Scan(&v.OrderNo, &v.MerchantOrderNo, &v.Subject, &v.Amount, &v.Currency, &v.Method, &v.PaymentScene, &v.PayerReady, &v.H5Ready, &v.Status, &v.ExpiresAt, &v.PaymentNo, &v.PresentationType, &v.Presentation)
	if errors.Is(e, sql.ErrNoRows) {
		return v, status.Error(codes.NotFound, "payment not found")
	}
	return v, e
}

func (s Service) query(ctx context.Context, raw []byte) (any, error) {
	var r struct {
		MerchantID uint64 `json:"merchant_id"`
		OrderNo    string `json:"order_no"`
	}
	if e := rpcwire.Decode(raw, &r); e != nil {
		return nil, e
	}
	if r.MerchantID == 0 || !orderCode.MatchString(r.OrderNo) || len(r.OrderNo) > 64 {
		return nil, rpcwire.Bad("invalid payment query")
	}
	return view(ctx, s.DB, r.MerchantID, r.OrderNo)
}

func (s Service) create(ctx context.Context, raw []byte) (any, error) {
	var r CreateRequest
	if e := rpcwire.Decode(raw, &r); e != nil {
		return nil, e
	}
	return s.Create(ctx, r)
}

func (s Service) Create(ctx context.Context, r CreateRequest) (PaymentView, error) {
	r.Payment.PaymentScene = strings.ToUpper(strings.TrimSpace(r.Payment.PaymentScene))
	if r.Payment.PaymentScene == "" {
		r.Payment.PaymentScene = "NATIVE"
	}
	r.Payment.PayerOpenID = strings.TrimSpace(r.Payment.PayerOpenID)
	r.Payment.PayerClientIP = strings.TrimSpace(r.Payment.PayerClientIP)
	r.ClientIP = r.Payment.PayerClientIP
	if e := r.validate(); e != nil {
		return PaymentView{}, e
	}
	canonicalPayment := r.Payment
	canonicalPayment.PayerClientIP = ""
	canonical, e := json.Marshal(canonicalPayment)
	if e != nil {
		return PaymentView{}, e
	}
	hash := sha256.Sum256(canonical)
	for i := 0; i < 4; i++ {
		v, e := s.createOnce(ctx, r, hash)
		if e == nil {
			return v, nil
		}
		var me *mysql.MySQLError
		if !errors.As(e, &me) || (me.Number != 1062 && me.Number != 1213) {
			return v, e
		}
		if ctx.Err() != nil {
			return v, ctx.Err()
		}
	}
	return PaymentView{}, status.Error(codes.Aborted, "concurrent order creation; retry with original idempotency key")
}

func (s Service) createOnce(ctx context.Context, r CreateRequest, hash [32]byte) (PaymentView, error) {
	var empty PaymentView
	tx, e := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if e != nil {
		return empty, e
	}
	defer tx.Rollback()
	var no string
	var stored []byte
	conflict := status.Error(codes.AlreadyExists, "order or idempotency key already used with different request")
	e = tx.QueryRowContext(ctx, "SELECT biz_no,request_hash FROM open_idempotency WHERE merchant_id=? AND idem_key=? FOR UPDATE", r.MerchantID, r.IdempotencyKey).Scan(&no, &stored)
	if e == nil {
		if !equalHash(stored, hash) {
			return empty, conflict
		}
		v, e := view(ctx, tx, r.MerchantID, no)
		if e != nil {
			return empty, e
		}
		return v, tx.Commit()
	}
	if e != sql.ErrNoRows {
		return empty, e
	}
	p := r.Payment
	e = tx.QueryRowContext(ctx, "SELECT biz_no,request_hash FROM biz_order_request WHERE merchant_id=? AND merchant_order_no=? FOR UPDATE", r.MerchantID, p.MerchantOrderNo).Scan(&no, &stored)
	if e == nil {
		if !equalHash(stored, hash) {
			return empty, conflict
		}
	} else if e == sql.ErrNoRows {
		expiry, e := s.paymentExpiry(ctx, p.ExpireSeconds)
		if e != nil {
			return empty, e
		}
		p.ExpireSeconds = expiry
		id, e := auth.Random(18)
		if e != nil {
			return empty, e
		}
		no = "B" + id
		if _, e = tx.ExecContext(ctx, "INSERT INTO biz_order(biz_no,merchant_id,merchant_order_no,amount,currency,status) VALUES(?,?,?,?,?,'CREATED')", no, r.MerchantID, p.MerchantOrderNo, p.Amount, p.Currency); e != nil {
			return empty, e
		}
		payerCipher := ""
		if p.PayerOpenID != "" {
			payerCipher, e = secret.Seal(s.Key, []byte(p.PayerOpenID), []byte(no+":payer-openid"))
			if e != nil {
				return empty, e
			}
		}
		if _, e = tx.ExecContext(ctx, "INSERT INTO biz_order_request(biz_no,merchant_id,merchant_order_no,request_hash,payment_method,payment_scene,payer_openid,client_ip,subject,notify_url,return_url,expires_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,TIMESTAMPADD(SECOND,?,UTC_TIMESTAMP(6)))", no, r.MerchantID, p.MerchantOrderNo, hash[:], p.PaymentMethod, p.PaymentScene, payerCipher, r.ClientIP, p.Subject, p.NotifyURL, p.ReturnURL, p.ExpireSeconds); e != nil {
			return empty, e
		}
	} else {
		return empty, e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO open_idempotency(merchant_id,idem_key,request_hash,biz_no) VALUES(?,?,?,?)", r.MerchantID, r.IdempotencyKey, hash[:], no); e != nil {
		return empty, e
	}
	v, e := view(ctx, tx, r.MerchantID, no)
	if e != nil {
		return empty, e
	}
	return v, tx.Commit()
}

func equalHash(stored []byte, h [32]byte) bool {
	return len(stored) == 32 && string(stored) == string(h[:])
}
