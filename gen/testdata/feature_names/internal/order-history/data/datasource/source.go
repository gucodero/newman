package datasource

type Source struct{}

func NewSourceSingleton() *Source { return &Source{} }
