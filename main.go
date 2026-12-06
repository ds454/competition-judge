package main

import (
	"fmt"
	"net"

	"github.com/ds454/competition-judge/src/config"
	"github.com/ds454/competition-judge/src/log"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"
)

func main() {
	log.Info("Starting auth service...")

	config := config.GetConfig()

	log.Debug("Setting up redis client...")
	redis := rediswrap.GetClient(*config)

	log.Debug("Setting up user service client...")
	userservice.InitChannel(config.UserServiceHost, config.UserServicePort)

	authServer := &grpcauth.AuthServer{
		Redis: redis,
	}

	server := grpc.NewServer()
	genauth.RegisterAuthServer(server, authServer)
	authv3.RegisterAuthorizationServer(server, authServer)

	if config.EnableReflection == 1 {
		log.Warn("Enabling reflection. This may not be safe in production.")
		reflection.Register(server)
	}

	log.Debug("Setting up tcp listener...")
	listen, err := net.Listen("tcp", fmt.Sprintf(":%d", config.GrpcListenPort))
	if err != nil {
		log.Error("Unable to bind to port '%d':", config.GrpcListenPort)
		log.Abort("%v", err)
	}

	log.Debug("Starting grpc server")
	if err := server.Serve(listen); err != nil {
		log.Error("Unable to start GRPC server:")
		log.Abort("%v", err)
	}
}
