package queue

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/devops-institute/aform/internal/secrets"
	amqp "github.com/rabbitmq/amqp091-go"
)

const QueueName = "submissions"

// amqpChannel captures the channel operations we use, so tests can stub them
// without dialing RabbitMQ.
type amqpChannel interface {
	PublishWithContext(ctx context.Context, exchange, key string, mandatory, immediate bool, msg amqp.Publishing) error
	Consume(queue, consumer string, autoAck, exclusive, noLocal, noWait bool, args amqp.Table) (<-chan amqp.Delivery, error)
	Close() error
}

// amqpConnection captures the connection ops we use (Close only).
type amqpConnection interface {
	Close() error
}

type RabbitMQ struct {
	conn    amqpConnection
	channel amqpChannel
}

type queueSecret struct {
	Host     string `json:"host"`
	Port     string `json:"port"`
	Username string `json:"username"`
	Password string `json:"password"`
	Vhost    string `json:"vhost"`
}

func Connect(url string) (*RabbitMQ, error) {
	if secretName := os.Getenv("QUEUE_SECRET_NAME"); secretName != "" {
		secret, err := secrets.Fetch(secretName)
		if err != nil {
			return nil, fmt.Errorf("failed to load queue secret: %w", err)
		}
		log.Printf("[INFO] Loaded RabbitMQ config from AWS Secrets Manager (secret=%s)", secretName)
		var s queueSecret
		if err := json.Unmarshal([]byte(secret), &s); err != nil {
			return nil, fmt.Errorf("failed to deserialize the secret queue: %w", err)
		}
		url = fmt.Sprintf("amqps://%s:%s@%s:%s/%s", s.Username, s.Password, s.Host, s.Port, s.Vhost)
	}

	tlsCfg := &tls.Config{
		InsecureSkipVerify: true,
	}
	conn, err := amqp.DialConfig(url, amqp.Config{
		TLSClientConfig: tlsCfg,
		Heartbeat:       10 * time.Second,
		Dial:            amqp.DefaultDial(30 * time.Second),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to connect to RabbitMQ: %w", err)
	}
	ch, err := conn.Channel()
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("failed to open channel: %w", err)
	}
	_, err = ch.QueueDeclare(QueueName, true, false, false, false, nil)
	if err != nil {
		ch.Close()
		conn.Close()
		return nil, fmt.Errorf("failed to declare queue: %w", err)
	}
	return &RabbitMQ{conn: conn, channel: ch}, nil
}

func (r *RabbitMQ) Publish(body []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return r.channel.PublishWithContext(ctx, "", QueueName, false, false, amqp.Publishing{
		ContentType:  "application/json",
		Body:         body,
		DeliveryMode: amqp.Persistent,
	})
}

func (r *RabbitMQ) Consume() (<-chan amqp.Delivery, error) {
	return r.channel.Consume(QueueName, "", false, false, false, false, nil)
}

func (r *RabbitMQ) Close() {
	if r.channel != nil {
		_ = r.channel.Close()
	}
	if r.conn != nil {
		_ = r.conn.Close()
	}
}

