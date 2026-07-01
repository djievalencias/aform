package queue

import amqp "github.com/rabbitmq/amqp091-go"

// Publisher is the consumer-facing contract for publishing submission messages.
// *RabbitMQ satisfies it. Handlers/tests depend on this, not the concrete type.
type Publisher interface {
	Publish(body []byte) error
	Close()
}

// Consumer is the worker-facing contract for receiving messages.
type Consumer interface {
	Consume() (<-chan amqp.Delivery, error)
	Close()
}
