// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

// Package storage provides a driver-agnostic blob store for user-uploaded
// files (e.g. compliance evidence). Callers are responsible for tenant
// authorization before calling Open/Delete — a Storage implementation only
// guarantees it will return exactly what was Saved under a given key, it is
// not itself an authorization boundary.
package storage

import (
	"context"
	"errors"
	"io"

	"github.com/google/uuid"
)

// ErrNotFound is returned by Open/Delete when the key does not exist.
var ErrNotFound = errors.New("storage: key not found")

// ErrUnreadable is returned by Open when something exists under the key but
// cannot be read as a stored file: permission denied, or not a regular file (a
// directory, a device, a named pipe). Unlike a transient I/O failure it does
// not go away on retry, so an integrity check treats it as a finding (#1628).
var ErrUnreadable = errors.New("storage: key exists but is not a readable regular file")

// Storage is the port for persisting uploaded file content.
// Save/Open/Delete operate on an opaque key — implementations decide their
// own internal layout (local filesystem path, S3 object key, etc.).
type Storage interface {
	// Save persists content under a new key namespaced by tenantID, and
	// returns that key. The key is server-generated ("<tenant>/<uuid><ext>");
	// only the extension of filename is kept, so a client-supplied name never
	// reaches storage.
	Save(ctx context.Context, tenantID uuid.UUID, filename string, content io.Reader) (key string, err error)

	// Open returns a reader for the content stored under key.
	// Returns ErrNotFound if the key does not exist.
	Open(ctx context.Context, key string) (io.ReadCloser, error)

	// Delete removes the content stored under key. Deleting a key that
	// does not exist is not an error (idempotent).
	Delete(ctx context.Context, key string) error
}
