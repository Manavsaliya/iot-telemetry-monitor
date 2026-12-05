package publisher

import (
	"container/list"
	"crypto/tls"
	"fmt"
	"log/slog"
	"sync"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	"github.com/manav/iot-telemetry-monitor/simulator/internal/config"
)

const maxBuffered = 100

// Publisher is one MQTT client (unique client ID) for one device.
type Publisher struct {
	client mqtt.Client
	topic  string
	log    *slog.Logger

	mu  sync.Mutex
	buf *list.List // offline messages, oldest dropped when full
}

func New(cfg config.Config, deviceID string, log *slog.Logger) *Publisher {
	p := &Publisher{
		topic: fmt.Sprintf("iot-assessment/%s/devices/%s/telemetry", cfg.Namespace, deviceID),
		log:   log.With("device", deviceID),
		buf:   list.New(),
	}
	scheme := "tcp"
	opts := mqtt.NewClientOptions()
	if cfg.MQTTTLS {
		scheme = "ssl"
		opts.SetTLSConfig(&tls.Config{MinVersion: tls.VersionTLS12})
	}
	opts.AddBroker(fmt.Sprintf("%s://%s:%d", scheme, cfg.MQTTHost, cfg.MQTTPort)).
		SetClientID("sim-" + cfg.Namespace + "-" + deviceID).
		SetUsername(cfg.MQTTUsername).
		SetPassword(cfg.MQTTPassword).
		SetCleanSession(true).
		SetKeepAlive(30 * time.Second).
		SetAutoReconnect(true).
		SetConnectRetry(true).
		SetConnectRetryInterval(2 * time.Second).
		SetMaxReconnectInterval(30 * time.Second).
		SetOnConnectHandler(func(mqtt.Client) {
			p.log.Info("mqtt connected")
			p.flush()
		}).
		SetConnectionLostHandler(func(_ mqtt.Client, err error) {
			p.log.Warn("mqtt connection lost", "err", err)
		}).
		SetReconnectingHandler(func(mqtt.Client, *mqtt.ClientOptions) {
			p.log.Info("mqtt reconnecting")
		})
	p.client = mqtt.NewClient(opts)
	return p
}

// Connect starts the connection without blocking; retries continue in the background.
func (p *Publisher) Connect() { p.client.Connect() }

// Publish sends at QoS 1, or buffers (drop-oldest) while disconnected.
func (p *Publisher) Publish(payload []byte) {
	if !p.client.IsConnectionOpen() {
		p.enqueue(payload)
		return
	}
	p.send(payload)
}

func (p *Publisher) send(payload []byte) {
	tok := p.client.Publish(p.topic, 1, false, payload)
	go func() {
		if !tok.WaitTimeout(10*time.Second) || tok.Error() != nil {
			p.log.Warn("publish failed, buffering", "err", tok.Error())
			p.enqueue(payload)
		}
	}()
}

func (p *Publisher) enqueue(payload []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.buf.Len() >= maxBuffered {
		p.buf.Remove(p.buf.Front())
		p.log.Warn("offline buffer full, dropped oldest")
	}
	p.buf.PushBack(payload)
}

func (p *Publisher) flush() {
	p.mu.Lock()
	pending := p.buf
	p.buf = list.New()
	p.mu.Unlock()
	for e := pending.Front(); e != nil; e = e.Next() {
		p.send(e.Value.([]byte))
	}
	if n := pending.Len(); n > 0 {
		p.log.Info("flushed offline buffer", "count", n)
	}
}

func (p *Publisher) Close() {
	p.client.Disconnect(500)
}
