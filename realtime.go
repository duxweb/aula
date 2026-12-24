package aula

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/duxweb/runa/auth"
	authmiddleware "github.com/duxweb/runa/auth/middleware"
	"github.com/duxweb/runa/route"
)

// RealtimeMessage reaches open admin pages over a stream that tabs can
// share. It has the shape of Lumi's live events and of Runa's websocket
// packets: a channel, a type and a payload, so the transport (server-sent
// events now, a websocket later) can change without touching a message.
//
// The admin routes it by channel: "resources/<resource>" makes the lists and
// records of that resource refetch by themselves; "admin" with the type
// "actions" runs the actions in its payload; any other channel reaches the
// pages and admin extensions listening to it, such as "system/notices".
type RealtimeMessage struct {
	Channel string `json:"channel"`
	// Type says what happened: created, updated, deleted, or the channel's own.
	Type    string `json:"type"`
	Payload any    `json:"payload,omitempty"`
	// Recipients are administrator ids; none sends it to every open admin.
	Recipients []string `json:"recipients,omitempty"`
	// Permission, when set, limits it to admins who hold that permission.
	Permission string `json:"permission,omitempty"`
}

// RealtimeAction is one admin action a message on the "admin" channel runs,
// as a JSON page action: {"action": "toast", "params": {...}}. Built-in
// actions and the handlers module extensions register both work.
type RealtimeAction struct {
	Action string         `json:"action"`
	Params map[string]any `json:"params,omitempty"`
}

// RealtimePublish delivers a message from a module running in another process.
var RealtimePublish = RequestOf[RealtimeMessage, bool]("aula.realtime.publish")

// PublishResource tells the admins viewing a resource that rows changed, so
// their lists and records refetch: change is created, updated or deleted.
func (kit *Kit) PublishResource(ctx context.Context, resource, change string, ids ...any) error {
	payload := map[string]any{}
	if len(ids) > 0 {
		payload["ids"] = ids
	}
	return kit.Publish(ctx, RealtimeMessage{Channel: "resources/" + strings.Trim(resource, "/"), Type: change, Payload: payload})
}

// RunActions runs admin actions in the given admins' open pages, such as a
// toast or a navigation; no recipients means every open admin.
func (kit *Kit) RunActions(ctx context.Context, recipients []string, actions ...RealtimeAction) error {
	return kit.Publish(ctx, RealtimeMessage{Channel: "admin", Type: "actions", Payload: map[string]any{"actions": actions}, Recipients: recipients})
}

type realtimeDelivery struct {
	frame      []byte
	permission string
}

type realtimeClient struct {
	partition string
	admin     string
	messages  chan realtimeDelivery
}

type realtimeHub struct {
	mu       sync.RWMutex
	clients  map[*realtimeClient]struct{}
	sequence atomic.Uint64
}

func newRealtimeHub() *realtimeHub {
	return &realtimeHub{clients: map[*realtimeClient]struct{}{}}
}

// Publish sends a message to the matching admins' open pages. It never
// blocks: a page that falls behind loses messages, not the sender.
func (kit *Kit) Publish(ctx context.Context, message RealtimeMessage) error {
	if strings.TrimSpace(message.Channel) == "" || strings.TrimSpace(message.Type) == "" {
		return errors.New("aula: a realtime message needs a channel and a type")
	}
	// A plugin process hands it to the host, which holds the open streams.
	if kit.eventTransport != nil {
		_, err := Request(ctx, kit, RealtimePublish, message)
		return err
	}
	return kit.realtime.publish(kit.Partition(ctx), message)
}

func (hub *realtimeHub) publish(partition string, message RealtimeMessage) error {
	body, err := json.Marshal(map[string]any{"channel": message.Channel, "type": message.Type, "payload": message.Payload, "date": time.Now().UTC().Format(time.RFC3339)})
	if err != nil {
		return err
	}
	frame := []byte(fmt.Sprintf("id: %d\ndata: %s\n\n", hub.sequence.Add(1), body))
	wanted := map[string]bool{}
	for _, id := range message.Recipients {
		wanted[id] = true
	}
	hub.mu.RLock()
	targets := make([]*realtimeClient, 0, len(hub.clients))
	for client := range hub.clients {
		if client.partition != partition {
			continue
		}
		if len(wanted) > 0 && !wanted[client.admin] {
			continue
		}
		targets = append(targets, client)
	}
	hub.mu.RUnlock()
	delivery := realtimeDelivery{frame: frame, permission: message.Permission}
	for _, client := range targets {
		select {
		case client.messages <- delivery:
		default:
		}
	}
	return nil
}

// Connected reports whether an administrator has the admin open now in any partition.
// Multi-partition hosts should prefer ConnectedContext.
func (kit *Kit) Connected(admin string) bool {
	if kit.realtime == nil {
		return false
	}
	kit.realtime.mu.RLock()
	defer kit.realtime.mu.RUnlock()
	for client := range kit.realtime.clients {
		if client.admin == admin {
			return true
		}
	}
	return false
}

// ConnectedContext reports whether an administrator has the admin open now in ctx's partition.
func (kit *Kit) ConnectedContext(ctx context.Context, admin string) bool {
	if kit.realtime == nil {
		return false
	}
	partition := kit.Partition(ctx)
	kit.realtime.mu.RLock()
	defer kit.realtime.mu.RUnlock()
	for client := range kit.realtime.clients {
		if client.partition == partition && client.admin == admin {
			return true
		}
	}
	return false
}

// registerRealtime mounts GET /api/admin/realtime, the admin's event stream,
// and answers publish requests from plugin processes.
func (kit *Kit) registerRealtime() error {
	if err := Handle(kit, RealtimePublish, func(ctx context.Context, message RealtimeMessage) (bool, error) {
		// Only the host holds streams; a plugin process passes the request on.
		if kit.eventTransport != nil {
			return false, ErrNoHandler
		}
		return true, kit.realtime.publish(kit.Partition(ctx), message)
	}); err != nil {
		return err
	}
	kit.admin.Get("/realtime", func(ctx *route.Context) error {
		info := AuthInfo(ctx)
		if info == nil || info.Data["id"] == nil {
			return ctx.Error(http.StatusUnauthorized, "Authentication is required")
		}
		currentInfo := info
		authName := info.Name
		baseCtx := auth.WithInfo(ctx.Context(), nil)
		validator, _ := kit.auth.Of(authName).(interface{ ValidateSession(any) error })
		refreshAuth := func() bool {
			if validator != nil && validator.ValidateSession(ctx) != nil {
				return false
			}
			if authName != "" && kit.auth.Of(authName) != nil {
				ctx.SetContext(baseCtx)
				probe := authmiddleware.Use(authName)(func(*route.Context) error { return nil })
				if err := probe(ctx); err != nil {
					return false
				}
				fresh := AuthInfo(ctx)
				if fresh == nil {
					return false
				}
				currentInfo = fresh
				ctx.SetContext(auth.WithInfo(baseCtx, currentInfo))
			}
			return true
		}
		controller := http.NewResponseController(ctx.Response())
		header := ctx.Response().Header()
		header.Set("Content-Type", "text/event-stream")
		header.Set("Cache-Control", "no-store")
		header.Set("X-Accel-Buffering", "no")
		ctx.Response().WriteHeader(http.StatusOK)
		client := &realtimeClient{
			partition: kit.Partition(ctx.Context()),
			admin:     fmt.Sprint(info.Data["id"]),
			messages:  make(chan realtimeDelivery, 32),
		}
		kit.realtime.mu.Lock()
		kit.realtime.clients[client] = struct{}{}
		kit.realtime.mu.Unlock()
		defer func() {
			kit.realtime.mu.Lock()
			delete(kit.realtime.clients, client)
			kit.realtime.mu.Unlock()
		}()
		// The first frame says how long to wait before reconnecting; Lumi reconnects with its own backoff.
		if _, err := ctx.Response().Write([]byte("retry: 3000\n: ready\n\n")); err != nil {
			return nil
		}
		_ = controller.Flush()
		heartbeat := time.NewTicker(25 * time.Second)
		defer heartbeat.Stop()
		done := ctx.Context().Done()
		for {
			var delivery realtimeDelivery
			isHeartbeat := false
			select {
			case <-done:
				return nil
			case delivery = <-client.messages:
			case <-heartbeat.C:
				isHeartbeat = true
				delivery = realtimeDelivery{frame: []byte(": ping\n\n")}
			}
			if !refreshAuth() {
				return nil
			}
			if !isHeartbeat && delivery.permission != "" && kit.auth.Checker().Check(ctx, currentInfo, delivery.permission) != nil {
				continue
			}
			if _, err := ctx.Response().Write(delivery.frame); err != nil {
				return nil
			}
			if err := controller.Flush(); err != nil {
				return nil
			}
		}
	}).Name("aula.realtime").Summary("Admin event stream").SkipPermission().SkipDoc()
	return nil
}
