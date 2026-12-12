package newman_test

import (
	"errors"
	"fmt"

	"github.com/keltam-labs/newman"
)

type Database interface{ Query() string }

type PostgresDB struct{}

func (*PostgresDB) Query() string { return "SELECT * FROM users" }

func NewPostgresDB() Database { return &PostgresDB{} }

// Registering and resolving modules by hand. Generated code does the same
// automatically for every New<Name>Factory / New<Name>Singleton constructor.
func Example() {
	c := newman.NewContainer()
	newman.RegisterSingleton(c, newman.Infallible(NewPostgresDB))

	db, err := newman.Resolve[Database](c)
	if err != nil {
		panic(err)
	}
	fmt.Println(db.Query())
	// Output: SELECT * FROM users
}

func ExampleResolve_notRegistered() {
	c := newman.NewContainer()
	_, err := newman.Resolve[Database](c)
	fmt.Println(errors.Is(err, newman.ErrNotRegistered))
	fmt.Println(err)
	// Output:
	// true
	// newman: no module registered for type: newman_test.Database
}

func ExampleLazy() {
	var conn newman.Lazy[string]
	connect := func() (string, error) {
		fmt.Println("connecting...")
		return "connection", nil
	}
	fmt.Println(conn.Built())
	a, _ := conn.Get(connect)
	b, _ := conn.Get(connect)
	fmt.Println(a == b, conn.Built())
	// Output:
	// false
	// connecting...
	// true true
}

func ExampleRegisterFactory() {
	c := newman.NewContainer()
	n := 0
	newman.RegisterFactory(c, func() (int, error) { n++; return n, nil })
	fmt.Println(newman.MustResolve[int](c), newman.MustResolve[int](c))
	// Output: 1 2
}
