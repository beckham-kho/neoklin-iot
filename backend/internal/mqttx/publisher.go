package mqttx

import (
	"errors"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

type Publisher struct {
	client mqtt.Client
}

func NewPublisher(client mqtt.Client) *Publisher {
	return &Publisher{client: client}
}

func (p *Publisher) Connected() bool {
	return p.client.IsConnectionOpen()
}

func (p *Publisher) Publish(topic string, payload []byte) error {
	if !p.client.IsConnectionOpen() {
		return errors.New("broker tidak tersambung")
	}
	token := p.client.Publish(topic, 1, false, payload)
	if !token.WaitTimeout(5 * time.Second) {
		return errors.New("timeout menunggu konfirmasi broker")
	}
	return token.Error()
}
