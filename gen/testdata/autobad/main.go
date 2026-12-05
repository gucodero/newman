// Package main has auto modules that become scoped where nothing scoped is
// allowed.
package main

import "context"

type RequestService struct{ ctx context.Context }

// UsersService is scoped through RequestService.
type UsersService struct{ req *RequestService }

// AuditService is eager, but scoped through UsersService.
//
//newman:eager
type AuditService struct{ users *UsersService }

func NewmanScope(ctx context.Context) {}

// The application outlives every scope.
func NewmanApplication(users *UsersService) {}

func main() { _ = runApp(NewmanApplication) }
