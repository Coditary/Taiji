package web

import (
	"context"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const sendQueueSize = 256

// Client is one WebSocket peer.
type Client struct {
	hub         *Hub
	conn        *websocket.Conn
	send        chan []byte
	closeOnce   sync.Once
	ownerKey    string
	sessionID   string
	projectRoot string
	displayRoot string
}

func (c *Client) drop() {
	if c == nil || c.hub == nil {
		return
	}
	c.hub.unregister(c)
	if c.conn != nil {
		_ = c.conn.Close(websocket.StatusGoingAway, "slow consumer")
	}
}

func (c *Client) writePump(ctx context.Context) {
	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.hub.closed:
			return
		case msg, ok := <-c.send:
			if !ok {
				return
			}
			wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := c.conn.Write(wctx, websocket.MessageText, msg)
			cancel()
			if err != nil {
				c.drop()
				return
			}
		case <-ticker.C:
			wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := c.conn.Ping(wctx)
			cancel()
			if err != nil {
				c.drop()
				return
			}
		}
	}
}