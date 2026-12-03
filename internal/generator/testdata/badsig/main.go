package main

type T struct{}

func NewVariadicFactory(xs ...int) *T { return nil }

func NewGenericSingleton[X any]() *T { return nil }

func NewNothingFactory() {}

func NewTwoValuesSingleton() (*T, *T) { return nil, nil }

func NewOnlyErrorFactory() error { return nil }

// Not constructors: the name does not follow the convention.
func NewsletterFactory() int   { return 0 }
func NewFactory() int          { return 0 }
func BuildThingSingleton() int { return 0 }

func NewmanApplication() int { return 0 }
