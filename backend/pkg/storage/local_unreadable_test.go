// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

//go:build unix

package storage

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// #1628: something stored under a key that cannot be read as a file is
// ErrUnreadable, a finding for the integrity sweep, never a transient error.
func savedKey(t *testing.T, s *LocalStorage) (string, string) {
	t.Helper()
	key, err := s.Save(context.Background(), uuid.New(), "a.pdf", strings.NewReader("x"))
	require.NoError(t, err)
	return key, filepath.Join(s.BasePath, key)
}

func TestOpen_DirectoryInPlaceOfABlobIsUnreadable(t *testing.T) {
	s := newTestStorage(t)
	key, path := savedKey(t, s)
	require.NoError(t, os.Remove(path))
	require.NoError(t, os.Mkdir(path, 0o700))
	_, err := s.Open(context.Background(), key)
	require.True(t, errors.Is(err, ErrUnreadable), "got %v", err)
}

func TestOpen_PermissionDeniedIsUnreadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a 000 file")
	}
	s := newTestStorage(t)
	key, path := savedKey(t, s)
	require.NoError(t, os.Chmod(path, 0))
	_, err := s.Open(context.Background(), key)
	require.True(t, errors.Is(err, ErrUnreadable), "got %v", err)
}

// A named pipe planted in place of a blob must not block Open forever.
func TestOpen_NamedPipeDoesNotBlockAndIsUnreadable(t *testing.T) {
	s := newTestStorage(t)
	key, path := savedKey(t, s)
	require.NoError(t, os.Remove(path))
	require.NoError(t, syscall.Mkfifo(path, 0o600))
	done := make(chan error, 1)
	go func() { _, err := s.Open(context.Background(), key); done <- err }()
	select {
	case err := <-done:
		require.True(t, errors.Is(err, ErrUnreadable), "got %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("Open blocked on a named pipe")
	}
}

func TestOpen_ErrorsNeverCarryTheStoragePath(t *testing.T) {
	s := newTestStorage(t)
	key, path := savedKey(t, s)
	require.NoError(t, os.Remove(path))
	require.NoError(t, os.Mkdir(path, 0o700))
	_, err := s.Open(context.Background(), key)
	require.Error(t, err)
	require.NotContains(t, err.Error(), s.BasePath)
	require.NotContains(t, err.Error(), key)
}

// A symlink loop (ELOOP) or a symlink at all, in place of a blob, is unreadable.
func TestOpen_SymlinkLoopIsUnreadable(t *testing.T) {
	s := newTestStorage(t)
	key, path := savedKey(t, s)
	require.NoError(t, os.Remove(path))
	require.NoError(t, os.Symlink(filepath.Base(path), path))
	_, err := s.Open(context.Background(), key)
	require.True(t, errors.Is(err, ErrUnreadable), "got %v", err)
}
