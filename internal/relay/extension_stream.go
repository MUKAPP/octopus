package relay

import (
	"github.com/bestruirui/octopus/internal/extension"
	"github.com/looplj/axonhub/llm/httpclient"
	"github.com/looplj/axonhub/llm/streams"
)

type relayExtensionStream struct {
	streams.Stream[*httpclient.StreamEvent]
	session *extension.StreamSession
}

func (s *relayExtensionStream) Next() bool {
	next := s.Stream.Next()
	if !next {
		s.session.Close()
	}
	return next
}

func (s *relayExtensionStream) Close() error {
	s.session.Close()
	return s.Stream.Close()
}
