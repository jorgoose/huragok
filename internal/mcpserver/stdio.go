package mcpserver

import (
	"context"
	"errors"
	"io"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// A pipe can close stdin and still read stdout. The SDK treats EOF as a full
// disconnect and discards outstanding replies, so defer EOF until they are sent.
type pipeTransport struct {
	mcp.Transport
	cancelJobs context.CancelFunc
}

func (t pipeTransport) Connect(ctx context.Context) (mcp.Connection, error) {
	conn, err := t.Transport.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &pipeConn{Connection: conn, cancelJobs: t.cancelJobs, drained: sync.NewCond(&sync.Mutex{})}, nil
}

type pipeConn struct {
	mcp.Connection
	cancelJobs context.CancelFunc
	drained    *sync.Cond
	pending    int
	closed     bool
}

func (c *pipeConn) Read(ctx context.Context) (jsonrpc.Message, error) {
	msg, err := c.Connection.Read(ctx)
	if errors.Is(err, io.EOF) {
		c.cancelJobs() // unblock any long polls without waiting for their timeout
		c.drained.L.Lock()
		for c.pending > 0 && !c.closed {
			c.drained.Wait()
		}
		c.drained.L.Unlock()
	} else if req, ok := msg.(*jsonrpc.Request); ok && req.IsCall() {
		c.drained.L.Lock()
		c.pending++
		c.drained.L.Unlock()
	}
	return msg, err
}

func (c *pipeConn) Write(ctx context.Context, msg jsonrpc.Message) error {
	err := c.Connection.Write(ctx, msg)
	c.drained.L.Lock()
	if _, ok := msg.(*jsonrpc.Response); ok {
		c.pending--
	}
	if err != nil {
		c.closed = true
	}
	if c.pending == 0 || c.closed {
		c.drained.Signal()
	}
	c.drained.L.Unlock()
	return err
}

func (c *pipeConn) Close() error {
	c.drained.L.Lock()
	c.closed = true
	c.drained.Signal()
	c.drained.L.Unlock()
	return c.Connection.Close()
}
