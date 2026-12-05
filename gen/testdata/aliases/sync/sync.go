package sync

type Group struct{}

func NewGroupSingleton() *Group { return &Group{} }
