package mqttingest

import (
	"crypto/tls"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	"github.com/manav/iot-telemetry-monitor/backend/internal/config"
	"github.com/manav/iot-telemetry-monitor/backend/internal/store"
	"github.com/manav/iot-telemetry-monitor/backend/internal/validate"
)

type Stats struct {
	Received, Invalid atomic.Uint64
}

type Ingestor struct {
	client  mqtt.Client
	filter  string
	maxSkew time.Duration
	sink    func(store.Reading)
	log     *slog.Logger
	Stats   Stats
}

// New builds the client; sink is called per valid reading and must not block
// (paho delivers messages in order on one goroutine).
func New(cfg config.Config, sink func(store.Reading)) *Ingestor {
	in := &Ingestor{
		filter:  cfg.TopicFilter(),
		maxSkew: cfg.MaxSkew,
		sink:    sink,
		log:     slog.With("component", "mqtt"),
	}
	scheme := "tcp"
	opts := mqtt.NewClientOptions()
	if cfg.MQTTTLS {
		scheme = "ssl"
		opts.SetTLSConfig(&tls.Config{MinVersion: tls.VersionTLS12})
	}
	// Stable ID + persistent session: the broker queues QoS 1 messages
	// while we are down. OnConnect still resubscribes in case the session was lost.
	opts.AddBroker(fmt.Sprintf("%s://%s:%d", scheme, cfg.MQTTHost, cfg.MQTTPort)).
		SetClientID("backend-" + cfg.Namespace).
		SetUsername(cfg.MQTTUsername).
		SetPassword(cfg.MQTTPassword).
		SetCleanSession(false).
		SetKeepAlive(30 * time.Second).
		SetAutoReconnect(true).
		SetConnectRetry(true).
		SetConnectRetryInterval(2 * time.Second).
		SetMaxReconnectInterval(30 * time.Second).
		SetOnConnectHandler(in.onConnect).
		SetConnectionLostHandler(func(_ mqtt.Client, err error) {
			in.log.Warn("connection lost", "err", err)
		}).
		SetReconnectingHandler(func(mqtt.Client, *mqtt.ClientOptions) {
			in.log.Info("reconnecting")
		})
	in.client = mqtt.NewClient(opts)
	return in
}

func (in *Ingestor) onConnect(c mqtt.Client) {
	in.log.Info("connected", "filter", in.filter)
	tok := c.Subscribe(in.filter, 1, in.handle)
	go func() {
		if !tok.WaitTimeout(10*time.Second) || tok.Error() != nil {
			in.log.Error("subscribe failed", "err", tok.Error())
		}
	}()
}

func (in *Ingestor) handle(_ mqtt.Client, m mqtt.Message) {
	in.Stats.Received.Add(1)
	r, err := validate.Parse(m.Topic(), m.Payload(), time.Now(), in.maxSkew)
	if err != nil {
		n := in.Stats.Invalid.Add(1)
		in.log.Warn("invalid message dropped", "topic", m.Topic(), "err", err, "invalid_total", n)
		return
	}
	in.sink(r)
}

// Start begins connecting in the background; retries continue until Stop.
func (in *Ingestor) Start() { in.client.Connect() }

func (in *Ingestor) Connected() bool { return in.client.IsConnectionOpen() }

func (in *Ingestor) Stop() { in.client.Disconnect(1000) }
