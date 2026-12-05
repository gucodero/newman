// Package main embeds modules in other modules: newman calls only the Init
// and Close that a type declares, not those it gets from an embedded field,
// which belong to the embedded module. It also has a module named like its
// embedded field's type, and one named like a method of the generated code.
package main

import (
	"fmt"
	"net/http"
)

var events []string

// BaseService is a module, embedded in other modules.
type BaseService struct {
	inits int `newman:"-"`
}

func (b *BaseService) Init() {
	b.inits++
	events = append(events, fmt.Sprintf("init base %d", b.inits))
}

func (b *BaseService) Close() error {
	events = append(events, "close base")
	return nil
}

type UsersService struct{ *BaseService }

type OrdersService struct{ *BaseService }

// AuditService declares its own Init and Close.
type AuditService struct{ *BaseService }

func (a *AuditService) Init() { events = append(events, "init audit") }

func (a *AuditService) Close() { events = append(events, "close audit") }

func NewHTTPClientSingleton() *http.Client { return &http.Client{} }

// Client has a field named Client, like the struct.
type Client struct{ *http.Client }

// Close is named like the method of newmanModules that closes the modules.
type Close struct{ Users *UsersService }

func NewmanApplication(u *UsersService, o *OrdersService, a *AuditService, c *Client, cl *Close) {
	events = append(events, fmt.Sprintf("app shares base: %v", u.BaseService == o.BaseService && cl.Users == u))
}

func main() {
	err := runApp(NewmanApplication)
	fmt.Println(events, err)
}
