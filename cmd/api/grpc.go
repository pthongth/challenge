package main

import (
	"log/slog"
	"net"

	"google.golang.org/grpc"

	"backend-challenge/internal/adapter/handler/grpcapi"
	userv1 "backend-challenge/internal/adapter/handler/grpcapi/pb/userv1"
	"backend-challenge/internal/config"
	"backend-challenge/internal/core/port"
)

func startGRPC(cfg *config.Config, svc port.UserService, tokens port.TokenProvider, logger *slog.Logger, errCh chan<- error) func() {
	if cfg.GRPCAddr == "" {
		return func() {}
	}

	listener, err := net.Listen("tcp", cfg.GRPCAddr)
	if err != nil {
		errCh <- err
		return func() {}
	}

	server := grpc.NewServer(grpc.UnaryInterceptor(grpcapi.AuthInterceptor(tokens)))
	userv1.RegisterUserServiceServer(server, grpcapi.NewServer(svc))

	go func() {
		logger.Info("grpc server listening", "addr", cfg.GRPCAddr)
		if err := server.Serve(listener); err != nil {
			errCh <- err
		}
	}()

	return server.GracefulStop
}
