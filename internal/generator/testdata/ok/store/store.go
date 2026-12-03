package store

import "errors"

type Store interface{ Get(key string) string }

type mapStore map[string]string

func (m mapStore) Get(key string) string { return m[key] }

var Fail bool

func NewStoreSingleton() (Store, error) {
	if Fail {
		return nil, errors.New("store unavailable")
	}
	return mapStore{"greeting": "hello"}, nil
}
