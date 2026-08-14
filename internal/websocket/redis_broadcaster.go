package websocket

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"example.com/highload/dialog-svc/internal/metrics"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const (
	// presenceTTL — время жизни записи presence. Должно быть заметно больше
	// периода heartbeat, чтобы кратковременные паузы не помечали пользователя offline.
	presenceTTL = 60 * time.Second

	// presenceHeartbeat — как часто обновлять TTL presence для активных соединений.
	presenceHeartbeat = 20 * time.Second

	// presenceKeyPrefix — префикс Redis-ключа для presence.
	presenceKeyPrefix = "presence"
)

// redisEvent — событие, передаваемое через Redis Pub/Sub между репликами.
type redisEvent struct {
	TargetUserID uuid.UUID `json:"target_user_id"`
	Event        Event     `json:"event"`
	FromInstance string    `json:"from_instance"`
	SentAt       time.Time `json:"sent_at"`
}

// RedisBroadcaster реализует Broadcaster поверх Redis Pub/Sub + presence.
//
// Каждая реплика подписана на свой канал ws:instance:{instanceID}.
// При отправке сообщения:
//  1. Сообщение сохраняется в Postgres (вызывающий код).
//  2. Смотрим presence получателя в Redis.
//  3. Если получатель online на текущей реплике — доставляем локально.
//  4. Если на другой реплике — публикуем в её канал.
//  5. Если offline — ничего не делаем; клиент заберёт через /list.
type RedisBroadcaster struct {
	instanceID string
	hub        *Hub
	client     *redis.Client
	ctx        context.Context
	cancel     context.CancelFunc
}

// NewRedisBroadcaster создаёт Redis-бродкастер.
func NewRedisBroadcaster(instanceID string, hub *Hub, redisAddr, redisPassword string) *RedisBroadcaster {
	ctx, cancel := context.WithCancel(context.Background())
	return &RedisBroadcaster{
		instanceID: instanceID,
		hub:        hub,
		client: redis.NewClient(&redis.Options{
			Addr:     redisAddr,
			Password: redisPassword,
			DB:       0,
		}),
		ctx:    ctx,
		cancel: cancel,
	}
}

// Run запускает Redis subscriber и heartbeat-воркер.
// Должен выполняться в отдельной goroutine.
func (b *RedisBroadcaster) Run() {
	go b.subscribe()
	go b.presenceHeartbeat()
}

// Close завершает работу бродкастера.
func (b *RedisBroadcaster) Close() error {
	b.cancel()
	return b.client.Close()
}

// Push отправляет событие пользователю через локальный Hub или Redis Pub/Sub.
func (b *RedisBroadcaster) Push(userID uuid.UUID, event Event) error {
	// Сначала пробуем локальную доставку — самый быстрый путь.
	if b.hub.hasConnections(userID) {
		return b.hub.Push(userID, event)
	}

	// Смотрим presence получателя.
	instance, err := b.client.Get(b.ctx, presenceKey(userID)).Result()
	if err == redis.Nil {
		// Пользователь offline — ничего не делаем. Сообщение уже в Postgres,
		// клиент заберёт его через GET /dialog/{user_id}/list при reconnect.
		return nil
	}
	if err != nil {
		slog.Warn("redis presence lookup failed", "user_id", userID, "error", err)
		metrics.RedisPublishErrorsTotal.Inc()
		return nil
	}

	// Если получатель на текущей реплике, но hasConnections вернул false —
	// состояние race, ничего не делаем.
	if instance == b.instanceID {
		return nil
	}

	// Публикуем событие в канал реплики, где сидит получатель.
	payload := redisEvent{
		TargetUserID: userID,
		Event:        event,
		FromInstance: b.instanceID,
		SentAt:       time.Now().UTC(),
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	channel := instanceChannel(instance)
	if err := b.client.Publish(b.ctx, channel, data).Err(); err != nil {
		slog.Warn("redis publish failed", "channel", channel, "error", err)
		metrics.RedisPublishErrorsTotal.Inc()
		return nil
	}

	metrics.RedisPublishTotal.Inc()
	return nil
}

// Broadcast рассылает событие всем подключённым пользователям текущей реплики.
// Глобальный broadcast через Redis здесь не реализован — для диалогов он не нужен.
func (b *RedisBroadcaster) Broadcast(event Event) error {
	return b.hub.Broadcast(event)
}

// RegisterPresence записывает в Redis, что пользователь online на этой реплике.
func (b *RedisBroadcaster) RegisterPresence(userID uuid.UUID) error {
	return b.client.Set(b.ctx, presenceKey(userID), b.instanceID, presenceTTL).Err()
}

// UnregisterPresence удаляет запись presence.
func (b *RedisBroadcaster) UnregisterPresence(userID uuid.UUID) error {
	// Удаляем только если запись принадлежит текущей реплике,
	// чтобы не сбить presence при reconnect на другой инстанс.
	script := `
		if redis.call("get", KEYS[1]) == ARGV[1] then
			return redis.call("del", KEYS[1])
		else
			return 0
		end
	`
	return b.client.Eval(b.ctx, script, []string{presenceKey(userID)}, b.instanceID).Err()
}

func (b *RedisBroadcaster) subscribe() {
	pubsub := b.client.Subscribe(b.ctx, instanceChannel(b.instanceID))
	defer func() { _ = pubsub.Close() }()

	ch := pubsub.Channel()
	for {
		select {
		case <-b.ctx.Done():
			return
		case msg, ok := <-ch:
			if !ok {
				return
			}
			b.handleRedisMessage(msg.Payload)
		}
	}
}

func (b *RedisBroadcaster) handleRedisMessage(payload string) {
	var re redisEvent
	if err := json.Unmarshal([]byte(payload), &re); err != nil {
		slog.Warn("failed to unmarshal redis event", "error", err)
		return
	}

	metrics.RedisSubscriberMessagesTotal.Inc()

	if !b.hub.hasConnections(re.TargetUserID) {
		// Пользователь уже отключился — игнорируем.
		return
	}

	if re.Event.Type == EventMessageNew {
		metrics.MessageDeliveryLatency.Observe(time.Since(re.SentAt).Seconds())
	}

	_ = b.hub.Push(re.TargetUserID, re.Event)
}

func (b *RedisBroadcaster) presenceHeartbeat() {
	ticker := time.NewTicker(presenceHeartbeat)
	defer ticker.Stop()

	for {
		select {
		case <-b.ctx.Done():
			return
		case <-ticker.C:
			b.renewPresence()
		}
	}
}

func (b *RedisBroadcaster) renewPresence() {
	b.hub.mu.RLock()
	userIDs := make([]uuid.UUID, 0, len(b.hub.clients))
	for uid := range b.hub.clients {
		userIDs = append(userIDs, uid)
	}
	b.hub.mu.RUnlock()

	for _, uid := range userIDs {
		key := presenceKey(uid)
		// Обновляем TTL только если запись всё ещё принадлежит текущей реплике.
		script := `
			if redis.call("get", KEYS[1]) == ARGV[1] then
				return redis.call("expire", KEYS[1], ARGV[2])
			else
				return 0
			end
		`
		if err := b.client.Eval(b.ctx, script, []string{key}, b.instanceID, presenceTTL.Seconds()).Err(); err != nil {
			slog.Warn("redis presence heartbeat failed", "user_id", uid, "error", err)
		}
	}
}

func presenceKey(userID uuid.UUID) string {
	return fmt.Sprintf("%s:%s", presenceKeyPrefix, userID.String())
}

func instanceChannel(instanceID string) string {
	return fmt.Sprintf("ws:instance:%s", instanceID)
}

// compile-time check
var _ Broadcaster = (*RedisBroadcaster)(nil)
