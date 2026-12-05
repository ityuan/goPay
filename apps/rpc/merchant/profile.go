package merchant

import (
	"context"
	"database/sql"
	"net/mail"
	"regexp"
	"strings"

	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type profile struct {
	DefaultFeeBP int    `json:"default_fee_bp"`
	Industry     string `json:"industry"`
	MerchantType string `json:"merchant_type"`
	MerchantID   uint64 `json:"merchant_id"`
	LegalName    string `json:"legal_name"`
	ContactName  string `json:"contact_name"`
	ContactEmail string `json:"contact_email"`
	ContactPhone string `json:"contact_phone"`
	Remark       string `json:"remark"`
	Version      uint64 `json:"version"`
}

var phonePattern = regexp.MustCompile(`^[+0-9() .-]{3,32}$`)

func validProfile(p profile) bool {
	if p.DefaultFeeBP < 0 || p.DefaultFeeBP > 10000 || len(p.Industry) > 128 || len(p.MerchantType) > 64 || p.MerchantID == 0 || len(p.LegalName) > 128 || len(p.ContactName) > 64 || len(p.ContactEmail) > 254 || len(p.ContactPhone) > 32 || len(p.Remark) > 512 {
		return false
	}
	if p.ContactEmail != "" {
		a, e := mail.ParseAddress(p.ContactEmail)
		if e != nil || a.Address != p.ContactEmail {
			return false
		}
	}
	return p.ContactPhone == "" || phonePattern.MatchString(p.ContactPhone)
}

func (s Service) merchantProfile(ctx context.Context, raw []byte, save bool) (any, error) {
	var p profile
	if e := rpcwire.Decode(raw, &p); e != nil {
		return nil, e
	}
	if p.MerchantID == 0 {
		return nil, rpcwire.Bad("merchant required")
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var mid uint64
	if e = tx.QueryRowContext(ctx, "SELECT id FROM merchant WHERE id=? FOR UPDATE", p.MerchantID).Scan(&mid); e == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "merchant not found")
	}
	if e != nil {
		return nil, e
	}
	var current profile
	current.MerchantID = mid
	current.DefaultFeeBP = 60
	e = tx.QueryRowContext(ctx, "SELECT legal_name,contact_name,contact_email,contact_phone,remark,version,industry,merchant_type,default_fee_bp FROM merchant_profile WHERE merchant_id=?", mid).Scan(&current.LegalName, &current.ContactName, &current.ContactEmail, &current.ContactPhone, &current.Remark, &current.Version, &current.Industry, &current.MerchantType, &current.DefaultFeeBP)
	if e != nil && e != sql.ErrNoRows {
		return nil, e
	}
	if !save {
		return current, tx.Commit()
	}
	p.Industry = strings.TrimSpace(p.Industry)
	p.MerchantType = strings.TrimSpace(p.MerchantType)
	p.LegalName = strings.TrimSpace(p.LegalName)
	p.ContactName = strings.TrimSpace(p.ContactName)
	p.ContactEmail = strings.TrimSpace(p.ContactEmail)
	p.ContactPhone = strings.TrimSpace(p.ContactPhone)
	p.Remark = strings.TrimSpace(p.Remark)
	if !validProfile(p) {
		return nil, rpcwire.Bad("invalid merchant profile")
	}
	if p.Version != current.Version {
		return nil, status.Error(codes.Aborted, "profile changed; reload")
	}
	if current.Version == 0 {
		_, e = tx.ExecContext(ctx, "INSERT INTO merchant_profile(merchant_id,legal_name,contact_name,contact_email,contact_phone,remark,industry,merchant_type,default_fee_bp) VALUES(?,?,?,?,?,?,?,?,?)", mid, p.LegalName, p.ContactName, p.ContactEmail, p.ContactPhone, p.Remark, p.Industry, p.MerchantType, p.DefaultFeeBP)
	} else {
		_, e = tx.ExecContext(ctx, "UPDATE merchant_profile SET legal_name=?,contact_name=?,contact_email=?,contact_phone=?,remark=?,industry=?,merchant_type=?,default_fee_bp=?,version=version+1 WHERE merchant_id=?", p.LegalName, p.ContactName, p.ContactEmail, p.ContactPhone, p.Remark, p.Industry, p.MerchantType, p.DefaultFeeBP, mid)
	}
	if e != nil {
		return nil, e
	}
	p.Version++
	return p, tx.Commit()
}

type settlementPolicy struct {
	MerchantID uint64 `json:"merchant_id"`
	Cycle      int    `json:"settlement_cycle_days"`
	Minimum    int64  `json:"minimum_payout_minor"`
	Version    uint64 `json:"version"`
}

func (s Service) settlementPolicy(ctx context.Context, raw []byte, save bool) (any, error) {
	var p settlementPolicy
	if e := rpcwire.Decode(raw, &p); e != nil {
		return nil, e
	}
	if p.MerchantID == 0 {
		return nil, rpcwire.Bad("merchant required")
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	var mid uint64
	if e = tx.QueryRowContext(ctx, "SELECT id FROM merchant WHERE id=? FOR UPDATE", p.MerchantID).Scan(&mid); e == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "merchant not found")
	}
	if e != nil {
		return nil, e
	}
	current := settlementPolicy{MerchantID: mid}
	e = tx.QueryRowContext(ctx, "SELECT settlement_cycle_days,minimum_payout_minor,version FROM merchant_settlement_policy WHERE merchant_id=?", mid).Scan(&current.Cycle, &current.Minimum, &current.Version)
	if e != nil && e != sql.ErrNoRows {
		return nil, e
	}
	if !save {
		return current, tx.Commit()
	}
	if p.Cycle < 1 || p.Cycle > 90 || p.Minimum < 0 || p.Minimum > 9007199254740991 {
		return nil, rpcwire.Bad("invalid settlement policy")
	}
	if p.Version != current.Version {
		return nil, status.Error(codes.Aborted, "policy changed; reload")
	}
	if current.Version == 0 {
		_, e = tx.ExecContext(ctx, "INSERT INTO merchant_settlement_policy(merchant_id,settlement_cycle_days,minimum_payout_minor) VALUES(?,?,?)", mid, p.Cycle, p.Minimum)
	} else {
		_, e = tx.ExecContext(ctx, "UPDATE merchant_settlement_policy SET settlement_cycle_days=?,minimum_payout_minor=?,version=version+1 WHERE merchant_id=?", p.Cycle, p.Minimum, mid)
	}
	if e != nil {
		return nil, e
	}
	p.Version++
	return p, tx.Commit()
}
