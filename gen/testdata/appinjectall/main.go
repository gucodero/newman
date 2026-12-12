// Package main has a //newman:inject on a parameter of NewmanApplication
// that receives every module of a type.
package main

import "github.com/keltam-labs/newman"

type Route struct{}

//newman:named n
func NewRouteFactory() Route { return Route{} }

//newman:inject all=n
func NewmanApplication(all newman.All[Route]) {}

func main() { _ = runApp(NewmanApplication) }
