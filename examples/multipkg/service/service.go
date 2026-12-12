// Package service contains the business logic.
package service

import (
	"strings"

	"github.com/keltam-labs/newman/examples/multipkg/logging"
	"github.com/keltam-labs/newman/examples/multipkg/order"
	"github.com/keltam-labs/newman/examples/multipkg/user"
)

// Report summarizes users and orders.
type Report struct {
	users  *user.Repository
	orders *order.Repository
	Log    *logging.Logger
}

// NewReportFactory builds a new Report on every resolution, each with its own
// logger, while the repositories are shared singletons.
func NewReportFactory(users *user.Repository, orders *order.Repository, log *logging.Logger) *Report {
	return &Report{users: users, orders: orders, Log: log}
}

// Summary returns a one-line summary.
func (r *Report) Summary() string {
	return "users=" + strings.Join(r.users.Names(), ",") + " orders=" + strings.Join(r.orders.IDs(), ",")
}
