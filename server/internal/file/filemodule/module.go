// Package filemodule wires the Files domain.
package filemodule

import (
	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/file/adapters/filedisk"
	"github.com/ahoy-network/ahoy/server/internal/file/adapters/filehttp"
	"github.com/ahoy-network/ahoy/server/internal/file/adapters/filepg"
	"github.com/ahoy-network/ahoy/server/internal/file/filesvc"
	"github.com/ahoy-network/ahoy/server/internal/txn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Deps are the module's dependencies.
type Deps struct {
	Pool   *pgxpool.Pool
	Tx     txn.Runner
	Events event.Publisher
	Dir    string // where the content is kept
}

// Module is the assembled domain.
type Module struct {
	Commands file.Commands
	Queries  file.Queries
	HTTP     *filehttp.Handler
}

// New wires the module. It fails when it cannot write in Dir.
func New(d Deps) (Module, error) {
	storage, err := filedisk.New(d.Dir)
	if err != nil {
		return Module{}, err
	}
	svc := filesvc.New(filepg.New(d.Pool), storage, d.Tx, d.Events)
	return Module{Commands: svc, Queries: svc, HTTP: filehttp.New(svc, svc)}, nil
}
