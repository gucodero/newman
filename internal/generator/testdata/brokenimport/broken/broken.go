// Package broken does not compile: loading a package that imports it must
// report the type error below.
package broken

type Greeter struct{}

var Count int = "s"
