package provider

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
)

func PrivatePEM(value string) (*rsa.PrivateKey, error) {
	b, rest := pem.Decode([]byte(value))
	if b == nil || len(rest) != 0 {
		return nil, errors.New("invalid RSA private PEM")
	}
	if k, e := x509.ParsePKCS1PrivateKey(b.Bytes); e == nil && k.N.BitLen() >= 2048 && k.Validate() == nil {
		return k, nil
	}
	v, e := x509.ParsePKCS8PrivateKey(b.Bytes)
	if e != nil {
		return nil, errors.New("invalid RSA private key")
	}
	k, ok := v.(*rsa.PrivateKey)
	if !ok || k.N.BitLen() < 2048 || k.Validate() != nil {
		return nil, errors.New("invalid RSA private key")
	}
	return k, nil
}

func PublicPEM(value string) (*rsa.PublicKey, error) {
	b, rest := pem.Decode([]byte(value))
	if b == nil || len(rest) != 0 {
		return nil, errors.New("invalid RSA public PEM")
	}
	if k, e := x509.ParsePKCS1PublicKey(b.Bytes); e == nil && k.N.BitLen() >= 2048 {
		return k, nil
	}
	v, e := x509.ParsePKIXPublicKey(b.Bytes)
	if e == nil {
		if k, ok := v.(*rsa.PublicKey); ok && k.N.BitLen() >= 2048 {
			return k, nil
		}
	}
	if c, e := x509.ParseCertificate(b.Bytes); e == nil {
		if k, ok := c.PublicKey.(*rsa.PublicKey); ok && k.N.BitLen() >= 2048 {
			return k, nil
		}
	}
	return nil, errors.New("invalid RSA public key")
}
