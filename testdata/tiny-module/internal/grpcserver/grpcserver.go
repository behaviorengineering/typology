package grpcserver

import "google.golang.org/grpc"

// Server is a gRPC delivery surface.
type Server struct{}

// New builds the gRPC server and registers the service on it, which is the
// mechanical signal for a gRPC delivery package.
func New() *grpc.Server {
	s := grpc.NewServer()
	RegisterDemoServer(s, &Server{})
	return s
}

// RegisterDemoServer stands in for a generated registration helper.
func RegisterDemoServer(s *grpc.Server, srv *Server) {
	_, _ = s, srv
}
