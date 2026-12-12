package api

import (
	"context"
	"net/http"

	"github.com/keltam-labs/newman"
)

type Controller struct{ Request *http.Request }
type MCP struct {
	Context  context.Context
	Services newman.Provider[newman.All[Service]]
}

type Service interface{ Handle() }
type Handler struct{}

func (*Handler) Handle() {}

//newman:named secondary
//newman:bind Service
func NewHandlerSingleton() *Handler { return &Handler{} }

type Hook struct{}

func NewHookSingleton() *Hook { return &Hook{} }
