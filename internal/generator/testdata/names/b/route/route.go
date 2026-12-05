// Package route shares its name, and that of its constructor, with another
// package.
package route

type Route struct{ Path string }

func NewHomeFactory() *Route { return &Route{Path: "/b"} }
