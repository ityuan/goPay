package merchant

import (
	"context"
	"errors"
	"strings"

	"github.com/go-sql-driver/mysql"
	"github.com/ityuan/goPay/pkg/rpcwire"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type createMerchantRequest struct {
	Code         string `json:"code"`
	Name         string `json:"name"`
	ContactName  string `json:"contact_name"`
	ContactPhone string `json:"contact_phone"`
	ContactEmail string `json:"contact_email"`
	Cycle        int    `json:"settlement_cycle_days"`
	FeeBP        int    `json:"default_fee_bp"`
	Status       int    `json:"status"`
}

func (s Service) createMerchant(ctx context.Context, raw []byte) (any, error) {
	var v createMerchantRequest
	if e := rpcwire.Decode(raw, &v); e != nil {
		return nil, e
	}
	v.Name = strings.TrimSpace(v.Name)
	v.Code = strings.TrimSpace(v.Code)
	p := profile{MerchantID: 1, ContactName: strings.TrimSpace(v.ContactName), ContactPhone: strings.TrimSpace(v.ContactPhone), ContactEmail: strings.TrimSpace(v.ContactEmail)}
	if !codePattern.MatchString(v.Code) || v.Name == "" || len(v.Name) > 128 || !validProfile(p) || v.Cycle < 0 || v.Cycle > 90 || v.FeeBP < 0 || v.FeeBP > 10000 || (v.Status != 0 && v.Status != 1) {
		return nil, rpcwire.Bad("invalid merchant information")
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	result, e := tx.ExecContext(ctx, "INSERT INTO merchant(merchant_code,name,status) VALUES(?,?,?)", v.Code, v.Name, v.Status)
	if e != nil {
		var duplicate *mysql.MySQLError
		if errors.As(e, &duplicate) && duplicate.Number == 1062 {
			return nil, status.Error(codes.AlreadyExists, "merchant code already exists")
		}
		return nil, e
	}
	id, e := result.LastInsertId()
	if e != nil {
		return nil, e
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO merchant_profile(merchant_id,contact_name,contact_phone,contact_email,default_fee_bp) VALUES(?,?,?,?,?)", id, p.ContactName, p.ContactPhone, p.ContactEmail, v.FeeBP); e != nil {
		return nil, e
	}
	if v.Cycle > 0 {
		if _, e = tx.ExecContext(ctx, "INSERT INTO merchant_settlement_policy(merchant_id,settlement_cycle_days,minimum_payout_minor) VALUES(?,?,0)", id, v.Cycle); e != nil {
			return nil, e
		}
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return map[string]int64{"id": id}, nil
}
