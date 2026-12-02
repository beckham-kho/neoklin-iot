package mqttx

import (
	"errors"
	"log/slog"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	"laundry/internal/config"
)

var subscriptions = []string{
	"laundry/+/+/status",
	"laundry/+/+/event",
}

func Connect(cfg config.Config, onMessage mqtt.MessageHandler, log *slog.Logger) (mqtt.Client, error) {
	opts := mqtt.NewClientOptions().
		AddBroker(cfg.MQTTURL).
		SetClientID(cfg.MQTTClientID).
		SetCleanSession(false).
		SetAutoReconnect(true).
		SetConnectRetry(true).
		SetConnectRetryInterval(3 * time.Second).
		SetKeepAlive(30 * time.Second).
		SetDefaultPublishHandler(onMessage)

	if cfg.MQTTUsername != "" {
		opts.SetUsername(cfg.MQTTUsername).SetPassword(cfg.MQTTPassword)
	}

	opts.SetOnConnectHandler(func(c mqtt.Client) {
		log.Info("terhubung ke broker MQTT", "url", cfg.MQTTURL)
		for _, topic := range subscriptions {
			token := c.Subscribe(topic, 1, onMessage)
			token.Wait()
			if err := token.Error(); err != nil {
				log.Error("subscribe gagal", "topic", topic, "err", err)
				continue
			}
			log.Info("subscribe", "topic", topic)
		}
	})
	opts.SetConnectionLostHandler(func(_ mqtt.Client, err error) {
		log.Warn("koneksi broker terputus, mencoba menyambung ulang", "err", err)
	})

	client := mqtt.NewClient(opts)
	token := client.Connect()
	if !token.WaitTimeout(10 * time.Second) {
		log.Warn("broker belum terjangkau, backend terus mencoba di latar belakang", "url", cfg.MQTTURL)
		return client, nil
	}
	if err := token.Error(); err != nil {
		return nil, errors.New("koneksi MQTT gagal: " + err.Error())
	}
	return client, nil
}
