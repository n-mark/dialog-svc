package metrics

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var (
	// HttpRequestsTotal — счётчик total-запросов (в т.ч. /metrics).
	HttpRequestsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "Total number of HTTP requests",
		},
		[]string{"method", "path", "status"},
	)

	// HttpRequestDuration — гистограмма длительности запросов.
	HttpRequestDuration = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "HTTP request duration in seconds",
			Buckets: []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10},
		},
		[]string{"method", "path", "status"},
	)

	// HttpRequestsInFlight — gauge активных запросов прямо сейчас.
	HttpRequestsInFlight = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Name: "http_requests_in_flight",
			Help: "Number of HTTP requests currently being processed",
		},
	)

	// UsersCreatedTotal - счетчик созданных пользователей
	UsersCreatedTotal = prometheus.NewCounter(
		prometheus.CounterOpts{
			Name: "users_created_total",
			Help: "Total number of users created",
		},
	)

	// ProfilesCreatedTotal - счетчик созданных профилей
	ProfilesCreatedTotal = prometheus.NewCounter(
		prometheus.CounterOpts{
			Name: "profiles_created_total",
			Help: "Total number of profiles created",
		},
	)

	// WebSocketConnectionsActive — gauge активных WebSocket-соединений.
	WebSocketConnectionsActive = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Name: "websocket_connections_active",
			Help: "Number of active WebSocket connections",
		},
	)

	// WebSocketConnectionsTotal — счётчик установленных WebSocket-соединений.
	WebSocketConnectionsTotal = prometheus.NewCounter(
		prometheus.CounterOpts{
			Name: "websocket_connections_total",
			Help: "Total number of WebSocket connections established",
		},
	)

	// WebSocketMessagesReceivedTotal — счётчик входящих WS-сообщений.
	WebSocketMessagesReceivedTotal = prometheus.NewCounter(
		prometheus.CounterOpts{
			Name: "websocket_messages_received_total",
			Help: "Total number of WebSocket messages received from clients",
		},
	)

	// WebSocketMessagesSentTotal — счётчик исходящих WS-сообщений.
	WebSocketMessagesSentTotal = prometheus.NewCounter(
		prometheus.CounterOpts{
			Name: "websocket_messages_sent_total",
			Help: "Total number of WebSocket messages sent to clients",
		},
	)

	// WebSocketSendErrorsTotal — счётчик ошибок отправки WS-сообщений.
	WebSocketSendErrorsTotal = prometheus.NewCounter(
		prometheus.CounterOpts{
			Name: "websocket_send_errors_total",
			Help: "Total number of WebSocket send errors",
		},
	)

	// WebSocketEventsDroppedTotal — счётчик событий, дропнутых из-за переполнения Hub.
	WebSocketEventsDroppedTotal = prometheus.NewCounter(
		prometheus.CounterOpts{
			Name: "websocket_events_dropped_total",
			Help: "Total number of WebSocket events dropped due to hub overload",
		},
	)

	// RedisPublishTotal — счётчик публикаций в Redis Pub/Sub.
	RedisPublishTotal = prometheus.NewCounter(
		prometheus.CounterOpts{
			Name: "redis_publish_total",
			Help: "Total number of Redis Pub/Sub publish calls",
		},
	)

	// RedisPublishErrorsTotal — счётчик ошибок публикаций в Redis Pub/Sub.
	RedisPublishErrorsTotal = prometheus.NewCounter(
		prometheus.CounterOpts{
			Name: "redis_publish_errors_total",
			Help: "Total number of Redis Pub/Sub publish errors",
		},
	)

	// RedisSubscriberMessagesTotal — счётчик сообщений, полученных из Redis Pub/Sub.
	RedisSubscriberMessagesTotal = prometheus.NewCounter(
		prometheus.CounterOpts{
			Name: "redis_subscriber_messages_total",
			Help: "Total number of messages received from Redis Pub/Sub",
		},
	)

	// MessageDeliveryLatency — гистограмма задержки доставки сообщений.
	MessageDeliveryLatency = prometheus.NewHistogram(
		prometheus.HistogramOpts{
			Name:    "message_delivery_latency_seconds",
			Help:    "Message delivery latency from persist to WebSocket push",
			Buckets: []float64{.001, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5},
		},
	)
)

func init() {
	prometheus.MustRegister(HttpRequestsTotal)
	prometheus.MustRegister(HttpRequestDuration)
	prometheus.MustRegister(HttpRequestsInFlight)
	prometheus.MustRegister(UsersCreatedTotal)
	prometheus.MustRegister(ProfilesCreatedTotal)
	prometheus.MustRegister(WebSocketConnectionsActive)
	prometheus.MustRegister(WebSocketConnectionsTotal)
	prometheus.MustRegister(WebSocketMessagesReceivedTotal)
	prometheus.MustRegister(WebSocketMessagesSentTotal)
	prometheus.MustRegister(WebSocketSendErrorsTotal)
	prometheus.MustRegister(WebSocketEventsDroppedTotal)
	prometheus.MustRegister(RedisPublishTotal)
	prometheus.MustRegister(RedisPublishErrorsTotal)
	prometheus.MustRegister(RedisSubscriberMessagesTotal)
	prometheus.MustRegister(MessageDeliveryLatency)
}

// Handler возвращает http.Handler для /metrics ( promhttp ).
func Handler() http.Handler {
	return promhttp.Handler()
}
