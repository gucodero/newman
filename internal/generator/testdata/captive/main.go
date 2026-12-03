package main

type Request struct{}

func NewRequestFactory() *Request { return &Request{} }

type Cache struct{ r *Request }

func NewCacheSingleton(r *Request) *Cache { return &Cache{r: r} }

func NewmanApplication(*Cache) {}

func main() { _ = runApp(NewmanApplication) }
