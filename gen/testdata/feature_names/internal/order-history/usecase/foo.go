package usecase

type Foo struct{}

func NewFooSingleton() *Foo { return &Foo{} }
