package main

import (
	"net/http"

	"example.com/twographs/api"
)

func NewmanApplication(hook *api.Hook)  {}
func NewmanScope(request *http.Request) {}

func main() {
	_ = runApp(NewmanApplication)
	_ = newmanBeginScope(nil)
}
