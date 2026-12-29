package main

import (
	"context"
	"google.golang.org/grpc"
	"net"
	"os"
	"unipush/sdk"
)

type mock struct {
	sdk.UnimplementedAdapterServer
	retried bool
}

func (m *mock) Call(ctx context.Context, r *sdk.Request) (*sdk.Result, error) {
	if r.Method == "Send" {
		if r.Content == "retry" && !m.retried {
			m.retried = true
			return &sdk.Result{ErrorCode: "RETRY", Retryable: true}, nil
		}
		if r.Target["name"] == "fail" {
			return &sdk.Result{ErrorCode: "NO_PERMISSION"}, nil
		}
		if r.Credential["token"] != "demo" || r.Type == "file" && string(r.File) != "binary" {
			return &sdk.Result{ErrorCode: "DATA_LOSS"}, nil
		}
	}
	return &sdk.Result{Protocol: "1"}, nil
}
func main() {
	l, e := net.Listen("unix", os.Args[1])
	if e != nil {
		panic(e)
	}
	s := grpc.NewServer()
	sdk.RegisterAdapterServer(s, &mock{})
	s.Serve(l)
}
