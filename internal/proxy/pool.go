package proxy

import "sync"

// bufferPool implements httputil.BufferPool. ReverseProxy copies response
// bodies through a buffer; pooling avoids allocating a fresh 32 KiB slice for
// every response, which would turn into GC pressure at 100k+ req/s.
type bufferPool struct{ p sync.Pool }

func newBufferPool(size int) *bufferPool {
	bp := &bufferPool{}
	bp.p.New = func() any {
		b := make([]byte, size)
		return &b
	}
	return bp
}

func (b *bufferPool) Get() []byte { return *(b.p.Get().(*[]byte)) }

// Put stores a pointer, not the slice itself: putting a slice header into a
// sync.Pool would allocate to box it into an interface.
func (b *bufferPool) Put(buf []byte) { b.p.Put(&buf) }
