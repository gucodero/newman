package c

type C struct{}

// The cycle is closed through an interface: Pinger is provided by package a
// in the real world, here it is a separate type to keep packages acyclic.
type Pinger interface{ Ping() }

func NewCSingleton(Pinger) *C { return &C{} }
