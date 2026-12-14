package api

import (
	"context"
	"time"

	"github.com/morrisraybrooks/cozen/internal/agent/chat"
	"github.com/morrisraybrooks/cozen/internal/agent/core"
	"github.com/morrisraybrooks/cozen/internal/api/handler"
)

// chatReplyTimeout bounds how long the chat agent gets to answer.
const chatReplyTimeout = 30 * time.Second

// registerChatBridge connects the console's chat box to the chat agent.
//
// Nothing ever called RegisterMessageHandler, so the handler map was always
// empty and every "chat" message fell through to a broadcast: the operator's
// own words came back and the chat agent never saw them.
func (h *Handler) registerChatBridge() {
	if h.WebSocketHandler == nil {
		return
	}

	h.WebSocketHandler.RegisterMessageHandler("chat", func(client *handler.WebSocketClient, msg handler.WebSocketMessage) {
		text, _ := msg.Data["message"].(string)
		if text == "" {
			return
		}

		agent := h.findChatAgent()
		if agent == nil {
			h.WebSocketHandler.SendChatMessage(client.SessionID, "chat",
				"The chat agent is not running, so nothing can answer right now.")
			return
		}

		// Answer off the read loop: a slow reply must not block the socket.
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), chatReplyTimeout)
			defer cancel()

			defer func() {
				if r := recover(); r != nil {
					h.Logger.Errorf("Chat reply panicked: %v", r)
					h.WebSocketHandler.SendChatMessage(client.SessionID, "chat",
						"Something went wrong while answering.")
				}
			}()

			h.WebSocketHandler.SendChatMessage(client.SessionID, "chat", agent.Respond(ctx, text))
		}()
	})
}

// findChatAgent returns the running chat agent, or nil if there is none.
func (h *Handler) findChatAgent() *chat.Agent {
	if h.Orchestrator == nil {
		return nil
	}
	for _, a := range h.Orchestrator.GetAll() {
		if c, ok := a.(*chat.Agent); ok && c.GetStatus() == core.AgentStatusRunning {
			return c
		}
	}
	return nil
}
