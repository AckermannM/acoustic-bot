package wire

import (
	"io"
	"net"
	"sync"
)

// Pipe copies between a and b in both directions until both are done, then
// closes them. When one side stops sending, the other is told so with a
// half-close where it supports one, so a request can still be answered.
// It returns the bytes copied each way.
func Pipe(a, b net.Conn) (aToB, bToA int64) {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		aToB = halfCopy(b, a)
	}()
	go func() {
		defer wg.Done()
		bToA = halfCopy(a, b)
	}()
	wg.Wait()
	a.Close()
	b.Close()
	return aToB, bToA
}

// halfCopy copies src to dst, then closes dst for writing. On an error it
// closes both, so the other direction ends too.
func halfCopy(dst, src net.Conn) int64 {
	n, err := io.Copy(dst, src)
	if err != nil {
		dst.Close()
		src.Close()
		return n
	}
	if cw, ok := dst.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	} else {
		// A yamux stream's Close is a half-close: it sends FIN and can
		// still read.
		dst.Close()
	}
	return n
}
