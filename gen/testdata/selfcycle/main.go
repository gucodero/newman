package main

type Node struct{ next *Node }

func NewNodeSingleton(next *Node) *Node { return &Node{next: next} }

func NewmanApplication(*Node) {}
