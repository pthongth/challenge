package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	userv1 "backend-challenge/internal/adapter/handler/grpcapi/pb/userv1"
)

func main() {
	addr := flag.String("addr", "localhost:50051", "gRPC server address")
	token := flag.String("token", "", "JWT for the authenticated GetUser call")
	email := flag.String("email", "grpc-demo@example.com", "email for the demo user")
	flag.Parse()

	conn, err := grpc.NewClient(*addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatalf("connect: %v", err)
	}
	defer conn.Close()
	client := userv1.NewUserServiceClient(conn)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	created, err := client.CreateUser(ctx, &userv1.CreateUserRequest{
		Name:     "gRPC Demo",
		Email:    *email,
		Password: "supersecret",
	})
	if err != nil {
		log.Fatalf("CreateUser: %v", err)
	}
	fmt.Printf("CreateUser -> id=%s name=%q email=%s\n", created.GetId(), created.GetName(), created.GetEmail())

	if _, err := client.GetUser(ctx, &userv1.GetUserRequest{Id: created.GetId()}); err != nil {
		fmt.Printf("GetUser without token -> code=%s (expected Unauthenticated)\n", status.Code(err))
	} else {
		log.Fatal("GetUser without token unexpectedly succeeded")
	}

	if *token == "" {
		fmt.Println("no -token given; skipping authenticated GetUser")
		return
	}
	authCtx := metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+*token)
	got, err := client.GetUser(authCtx, &userv1.GetUserRequest{Id: created.GetId()})
	if err != nil {
		log.Fatalf("GetUser with token: %v", err)
	}
	fmt.Printf("GetUser with token -> id=%s name=%q created_at=%s\n",
		got.GetId(), got.GetName(), got.GetCreatedAt().AsTime().Format(time.RFC3339))
}
