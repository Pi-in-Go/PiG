package unboundedreadall

import (
	"bytes"
	"io"
	"net/http"
)

type customEnvelope struct {
	Body io.ReadCloser
}

type bufferEnvelope struct {
	Body *bytes.Buffer
}

type guard struct {
	body io.Reader
}

func (g guard) Read(p []byte) (int, error) { return g.body.Read(p) }

func badWrappedBody(resp *http.Response) ([]byte, error) {
	return io.ReadAll(guard{body: resp.Body}) // want `unbounded io.ReadAll on .Body`
}

func badWrappedBodyUnkeyed(resp *http.Response) ([]byte, error) {
	return io.ReadAll(guard{resp.Body}) // want `unbounded io.ReadAll on .Body`
}

func goodWrappedBounded(resp *http.Response) ([]byte, error) {
	return io.ReadAll(guard{body: io.LimitReader(resp.Body, 1<<20)})
}

func goodLimitedReader(resp *http.Response) ([]byte, error) {
	return io.ReadAll(&io.LimitedReader{R: resp.Body, N: 1 << 20})
}

func badResponseBody(resp *http.Response) ([]byte, error) {
	return io.ReadAll(resp.Body) // want `unbounded io.ReadAll on .Body`
}

func badRequestBody(req *http.Request) ([]byte, error) {
	return io.ReadAll(req.Body) // want `unbounded io.ReadAll on .Body`
}

func badCustomReadCloser(env customEnvelope) ([]byte, error) {
	return io.ReadAll(env.Body) // want `unbounded io.ReadAll on .Body`
}

func goodLimitReader(resp *http.Response) ([]byte, error) {
	return io.ReadAll(io.LimitReader(resp.Body, 1<<20))
}

func goodMaxBytesInline(w http.ResponseWriter, req *http.Request) ([]byte, error) {
	return io.ReadAll(http.MaxBytesReader(w, req.Body, 1<<20))
}

func goodMaxBytesReassigned(w http.ResponseWriter, req *http.Request) ([]byte, error) {
	req.Body = http.MaxBytesReader(w, req.Body, 1<<20)
	return io.ReadAll(req.Body)
}

func goodNonReadCloserBody(env bufferEnvelope) ([]byte, error) {
	return io.ReadAll(env.Body)
}

func goodAllowed(resp *http.Response) ([]byte, error) {
	//portlint:allow unboundedreadall caller already capped via transport
	return io.ReadAll(resp.Body)
}
