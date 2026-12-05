// Package rpcwire provides the first-stage internal gRPC transport.
// A protobuf BytesValue envelope carries strictly decoded JSON commands.
// Only loopback TCP is supported in this development topology. Do not expose
// this transport across hosts until mTLS/service-specific ACLs are installed.
package rpcwire

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

const method = "/gopay.internal.v1.AdminService/Call"

type Command struct {
	Action string          `json:"action"`
	Body   json.RawMessage `json:"body"`
}
type (
	Handler func(context.Context, Command) (any, error)
	Server  struct {
		Handler Handler
		Key     []byte
	}
)
type service interface {
	Call(context.Context, *wrapperspb.BytesValue) (*wrapperspb.BytesValue, error)
}

func Decode(raw []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return status.Error(codes.InvalidArgument, "invalid request")
	}
	if d.Decode(new(any)) != io.EOF {
		return status.Error(codes.InvalidArgument, "invalid trailing JSON")
	}
	return nil
}
func Bad(msg string) error { return status.Error(codes.InvalidArgument, msg) }
func (s *Server) Call(ctx context.Context, in *wrapperspb.BytesValue) (*wrapperspb.BytesValue, error) {
	md, _ := metadata.FromIncomingContext(ctx)
	tokens := md.Get("x-internal-key")
	if len(tokens) != 1 || len(s.Key) != 32 || subtle.ConstantTimeCompare([]byte(tokens[0]), []byte(hex.EncodeToString(s.Key))) != 1 {
		return nil, status.Error(codes.Unauthenticated, "internal authentication required")
	}
	var c Command
	if err := Decode(in.Value, &c); err != nil {
		return nil, err
	}
	out, err := s.Handler(ctx, c)
	if err != nil {
		if _, ok := status.FromError(err); ok {
			return nil, err
		}
		return nil, status.Error(codes.Internal, "operation failed")
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, status.Error(codes.Internal, "encode response failed")
	}
	return wrapperspb.Bytes(b), nil
}

func callHandler(srv any, ctx context.Context, dec func(any) error, i grpc.UnaryServerInterceptor) (any, error) {
	in := new(wrapperspb.BytesValue)
	if err := dec(in); err != nil {
		return nil, err
	}
	if i == nil {
		return srv.(service).Call(ctx, in)
	}
	return i(ctx, in, &grpc.UnaryServerInfo{Server: srv, FullMethod: method}, func(ctx context.Context, req any) (any, error) {
		return srv.(service).Call(ctx, req.(*wrapperspb.BytesValue))
	})
}

func loopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	return err == nil && (host == "localhost" || net.ParseIP(host) != nil && net.ParseIP(host).IsLoopback())
}

func Serve(addr string, key []byte, h Handler) error {
	if !loopback(addr) || len(key) != 32 {
		return errors.New("loopback address and internal key required")
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer l.Close()
	s := NewServer(key, h)
	return s.Serve(l)
}

// NewServer is used by loopback service hosts and isolated integration tests.
func NewServer(key []byte, h Handler) *grpc.Server {
	s := grpc.NewServer(grpc.MaxRecvMsgSize(1<<20), grpc.MaxSendMsgSize(4<<20))
	s.RegisterService(&grpc.ServiceDesc{ServiceName: "gopay.internal.v1.AdminService", HandlerType: (*service)(nil), Methods: []grpc.MethodDesc{{MethodName: "Call", Handler: callHandler}}}, &Server{Handler: h, Key: key})
	return s
}

type Client struct {
	Conn *grpc.ClientConn
	Key  []byte
}

func Dial(addr string, key []byte) (Client, error) {
	if !loopback(addr) || len(key) != 32 {
		return Client{}, errors.New("loopback address and internal key required")
	}
	c, err := grpc.NewClient("passthrough:///"+addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	return Client{Conn: c, Key: key}, err
}

func (c Client) Call(ctx context.Context, action string, body any, out any) error {
	if strings.TrimSpace(action) == "" {
		return Bad("action required")
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	b, err := json.Marshal(Command{Action: action, Body: raw})
	if err != nil {
		return err
	}
	ctx = metadata.AppendToOutgoingContext(ctx, "x-internal-key", hex.EncodeToString(c.Key))
	resp := new(wrapperspb.BytesValue)
	if err = c.Conn.Invoke(ctx, method, wrapperspb.Bytes(b), resp); err != nil {
		return err
	}
	return json.Unmarshal(resp.Value, out)
}
