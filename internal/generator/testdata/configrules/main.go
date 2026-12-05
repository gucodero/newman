// Package main has constructors that newman.yaml declares, next to one that
// follows the conventions.
package main

type Config struct{ URL string }

func NewConfigSingleton() *Config { return &Config{URL: "memory://"} }

// A singleton, by the rule New*Client.
type HTTPClient struct{ cfg *Config }

func NewHTTPClient(cfg *Config) *HTTPClient { return &HTTPClient{cfg: cfg} }

// A factory, by the rule New*Handler, that takes the singleton.
type UsersHandler struct{ client *HTTPClient }

func NewUsersHandler(client *HTTPClient) *UsersHandler { return &UsersHandler{client: client} }

// Not a constructor: after New comes a lower-case letter, as with the
// conventions.
func NewsHandler() *UsersHandler { return nil }

func NewmanApplication(h *UsersHandler) {}

func main() { _ = runApp(NewmanApplication) }
