package queue

import (
	"context"
	"errors"
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeChannel records calls and lets tests control return values.
type fakeChannel struct {
	publishErr      error
	consumeErr      error
	closeErr        error
	consumeOut      chan amqp.Delivery
	publishedBody   []byte
	publishExchange string
	publishKey      string
	closed          bool
}

func (f *fakeChannel) PublishWithContext(_ context.Context, exchange, key string, _, _ bool, msg amqp.Publishing) error {
	f.publishExchange = exchange
	f.publishKey = key
	f.publishedBody = msg.Body
	return f.publishErr
}

func (f *fakeChannel) Consume(_, _ string, _, _, _, _ bool, _ amqp.Table) (<-chan amqp.Delivery, error) {
	if f.consumeErr != nil {
		return nil, f.consumeErr
	}
	if f.consumeOut == nil {
		f.consumeOut = make(chan amqp.Delivery)
	}
	return f.consumeOut, nil
}

func (f *fakeChannel) Close() error {
	f.closed = true
	return f.closeErr
}

type fakeConn struct {
	closed   bool
	closeErr error
}

func (c *fakeConn) Close() error {
	c.closed = true
	return c.closeErr
}

func TestRabbitMQ_Publish_Success_UsesDefaultExchangeAndQueueName(t *testing.T) {
	ch := &fakeChannel{}
	r := &RabbitMQ{channel: ch}

	require.NoError(t, r.Publish([]byte(`{"form_id":1}`)))
	assert.Equal(t, "", ch.publishExchange, "default exchange expected")
	assert.Equal(t, QueueName, ch.publishKey)
	assert.Equal(t, `{"form_id":1}`, string(ch.publishedBody))
}

func TestRabbitMQ_Publish_ChannelError_Propagates(t *testing.T) {
	ch := &fakeChannel{publishErr: errors.New("broker gone")}
	r := &RabbitMQ{channel: ch}

	err := r.Publish([]byte(`{}`))
	require.Error(t, err)
}

func TestRabbitMQ_Consume_ReturnsDeliveryChannel(t *testing.T) {
	out := make(chan amqp.Delivery, 1)
	ch := &fakeChannel{consumeOut: out}
	r := &RabbitMQ{channel: ch}

	got, err := r.Consume()
	require.NoError(t, err)
	// Push a delivery and ensure the caller sees it on the returned channel.
	go func() { out <- amqp.Delivery{Body: []byte("hi")} }()
	d := <-got
	assert.Equal(t, "hi", string(d.Body))
}

func TestRabbitMQ_Consume_Error_Propagates(t *testing.T) {
	ch := &fakeChannel{consumeErr: errors.New("not subscribed")}
	r := &RabbitMQ{channel: ch}

	_, err := r.Consume()
	require.Error(t, err)
}

func TestRabbitMQ_Close_ClosesBothChannelAndConn(t *testing.T) {
	ch := &fakeChannel{}
	conn := &fakeConn{}
	r := &RabbitMQ{channel: ch, conn: conn}

	r.Close()
	assert.True(t, ch.closed)
	assert.True(t, conn.closed)
}

func TestRabbitMQ_Close_NilFields_NoPanic(t *testing.T) {
	r := &RabbitMQ{}
	require.NotPanics(t, r.Close)
}

func TestRabbitMQ_Close_OnlyChannelSet_StillSafe(t *testing.T) {
	r := &RabbitMQ{channel: &fakeChannel{}}
	require.NotPanics(t, r.Close)
}

func TestRabbitMQ_Close_IgnoresUnderlyingCloseErrors(t *testing.T) {
	// Close() returns nothing — close errors are intentionally swallowed.
	ch := &fakeChannel{closeErr: errors.New("already closed")}
	conn := &fakeConn{closeErr: errors.New("already closed")}
	r := &RabbitMQ{channel: ch, conn: conn}

	require.NotPanics(t, r.Close)
}

// Compile-time guard that *RabbitMQ satisfies Publisher & Consumer.
var (
	_ Publisher = (*RabbitMQ)(nil)
	_ Consumer  = (*RabbitMQ)(nil)
)
