package grpcapi

import (
	"context"
	"errors"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	userv1 "backend-challenge/internal/adapter/handler/grpcapi/pb/userv1"
	"backend-challenge/internal/core/domain"
	"backend-challenge/internal/core/port"
)

type Server struct {
	userv1.UnimplementedUserServiceServer
	svc port.UserService
}

func NewServer(svc port.UserService) *Server {
	return &Server{svc: svc}
}

func (s *Server) CreateUser(ctx context.Context, req *userv1.CreateUserRequest) (*userv1.UserReply, error) {
	user, err := s.svc.Register(ctx, port.RegisterInput{
		Name:     req.GetName(),
		Email:    req.GetEmail(),
		Password: req.GetPassword(),
	})
	if err != nil {
		return nil, toStatus(err)
	}
	return toReply(user), nil
}

func (s *Server) GetUser(ctx context.Context, req *userv1.GetUserRequest) (*userv1.UserReply, error) {
	user, err := s.svc.GetByID(ctx, req.GetId())
	if err != nil {
		return nil, toStatus(err)
	}
	return toReply(user), nil
}

func toReply(u *domain.User) *userv1.UserReply {
	return &userv1.UserReply{
		Id:        u.ID,
		Name:      u.Name,
		Email:     u.Email,
		CreatedAt: timestamppb.New(u.CreatedAt),
	}
}

func toStatus(err error) error {
	var ve *domain.ValidationError
	switch {
	case errors.As(err, &ve):
		return status.Error(codes.InvalidArgument, ve.Error())
	case errors.Is(err, domain.ErrInvalidUserID):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, domain.ErrUserNotFound):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, domain.ErrEmailAlreadyExists):
		return status.Error(codes.AlreadyExists, err.Error())
	case errors.Is(err, domain.ErrInvalidCredentials):
		return status.Error(codes.Unauthenticated, err.Error())
	default:
		return status.Error(codes.Internal, "internal server error")
	}
}

var publicMethods = map[string]bool{
	userv1.UserService_CreateUser_FullMethodName: true,
}

func AuthInterceptor(tokens port.TokenProvider) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		if publicMethods[info.FullMethod] {
			return handler(ctx, req)
		}
		md, ok := metadata.FromIncomingContext(ctx)
		if !ok {
			return nil, status.Error(codes.Unauthenticated, "missing metadata")
		}
		values := md.Get("authorization")
		if len(values) == 0 {
			return nil, status.Error(codes.Unauthenticated, "missing authorization metadata")
		}
		const prefix = "bearer "
		header := values[0]
		if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
			return nil, status.Error(codes.Unauthenticated, "authorization must be: Bearer <token>")
		}
		if _, err := tokens.Validate(strings.TrimSpace(header[len(prefix):])); err != nil {
			return nil, status.Error(codes.Unauthenticated, "invalid or expired token")
		}
		return handler(ctx, req)
	}
}
