package relay

import (
	"errors"
	"io"

	"github.com/bestruirui/octopus/internal/op"
)

// relayDebugResponseBody 观察转换器之前实际读取的上游正文，保留 SSE 帧和错误正文。
// Close 直接委托原 body，不额外读取；未读到 EOF 的响应在调试接口中标为不完整。
type relayDebugResponseBody struct {
	io.ReadCloser
	logID           int64
	attemptIndex    int
	responseVersion uint64
}

func (b *relayDebugResponseBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 || err != nil {
		op.RelayLogStoreDebugResponse(b.logID, b.attemptIndex, b.responseVersion, p[:n], errors.Is(err, io.EOF))
	}
	return n, err
}
