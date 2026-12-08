// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

package scanner

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/opendefender/openrisk/internal/domain"
	authpkg "github.com/opendefender/openrisk/pkg/auth"
)

// --- fake Redis (KV + Locker) ----------------------------------------------

type fakeKV struct {
	mu       sync.Mutex
	store    map[string]string
	messages int
	last     interface{} // the last payload published
}

func newFakeKV() *fakeKV { return &fakeKV{store: map[string]string{}} }

func (f *fakeKV) Set(_ context.Context, k, v string, _ time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.store[k] = v
	return nil
}
func (f *fakeKV) Get(_ context.Context, k string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.store[k], nil
}
func (f *fakeKV) Del(_ context.Context, keys ...string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, k := range keys {
		delete(f.store, k)
	}
	return nil
}
func (f *fakeKV) Publish(_ context.Context, _ string, msg interface{}) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.messages++
	f.last = msg
	return nil
}
func (f *fakeKV) SetNX(_ context.Context, k, v string, _ time.Duration) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.store[k]; ok {
		return false, nil
	}
	f.store[k] = v
	return true, nil
}

// --- mock repositories -----------------------------------------------------

type mockConfigRepo struct {
	createFunc  func(context.Context, *domain.ScanConfig) error
	getByIDFunc func(context.Context, uuid.UUID, uuid.UUID) (*domain.ScanConfig, error)
	listFunc    func(context.Context, uuid.UUID) ([]domain.ScanConfig, error)
	updateFunc  func(context.Context, *domain.ScanConfig) error
	deleteFunc  func(context.Context, uuid.UUID, uuid.UUID) error
}

func (m *mockConfigRepo) Create(c context.Context, cfg *domain.ScanConfig) error {
	if m.createFunc != nil {
		return m.createFunc(c, cfg)
	}
	return nil
}
func (m *mockConfigRepo) GetByID(c context.Context, id, t uuid.UUID) (*domain.ScanConfig, error) {
	if m.getByIDFunc != nil {
		return m.getByIDFunc(c, id, t)
	}
	return nil, nil
}
func (m *mockConfigRepo) List(c context.Context, t uuid.UUID) ([]domain.ScanConfig, error) {
	if m.listFunc != nil {
		return m.listFunc(c, t)
	}
	return nil, nil
}
func (m *mockConfigRepo) Update(c context.Context, cfg *domain.ScanConfig) error {
	if m.updateFunc != nil {
		return m.updateFunc(c, cfg)
	}
	return nil
}
func (m *mockConfigRepo) Delete(c context.Context, id, t uuid.UUID) error {
	if m.deleteFunc != nil {
		return m.deleteFunc(c, id, t)
	}
	return nil
}
func (m *mockConfigRepo) ListDueScheduled(context.Context, time.Time) ([]domain.ScanConfig, error) {
	return nil, nil
}
func (m *mockConfigRepo) UpdateNextRun(context.Context, uuid.UUID, uuid.UUID, time.Time, time.Time) error {
	return nil
}

type mockJobRepo struct {
	createFunc      func(context.Context, *domain.ScanJob) error
	getByIDFunc     func(context.Context, uuid.UUID, uuid.UUID) (*domain.ScanJob, error)
	listFunc        func(context.Context, uuid.UUID) ([]domain.ScanJob, error)
	byStatusFunc    func(context.Context, uuid.UUID, domain.ScanJobStatus) ([]domain.ScanJob, error)
	countActiveFunc func(context.Context, uuid.UUID) (int64, error)
	updateFunc      func(context.Context, *domain.ScanJob) error
}

func (m *mockJobRepo) Create(c context.Context, j *domain.ScanJob) error {
	if m.createFunc != nil {
		return m.createFunc(c, j)
	}
	return nil
}
func (m *mockJobRepo) GetByID(c context.Context, id, t uuid.UUID) (*domain.ScanJob, error) {
	if m.getByIDFunc != nil {
		return m.getByIDFunc(c, id, t)
	}
	return nil, nil
}
func (m *mockJobRepo) List(c context.Context, t uuid.UUID) ([]domain.ScanJob, error) {
	if m.listFunc != nil {
		return m.listFunc(c, t)
	}
	return nil, nil
}
func (m *mockJobRepo) ListByStatus(c context.Context, t uuid.UUID, s domain.ScanJobStatus) ([]domain.ScanJob, error) {
	if m.byStatusFunc != nil {
		return m.byStatusFunc(c, t, s)
	}
	return nil, nil
}
func (m *mockJobRepo) CountActiveByTenant(c context.Context, t uuid.UUID) (int64, error) {
	if m.countActiveFunc != nil {
		return m.countActiveFunc(c, t)
	}
	return 0, nil
}
func (m *mockJobRepo) Update(c context.Context, j *domain.ScanJob) error {
	if m.updateFunc != nil {
		return m.updateFunc(c, j)
	}
	return nil
}

type mockAgentRepo struct {
	createFunc      func(context.Context, *domain.ScannerAgent) error
	getByIDFunc     func(context.Context, uuid.UUID, uuid.UUID) (*domain.ScannerAgent, error)
	byTokenHashFunc func(context.Context, string) (*domain.ScannerAgent, error)
	listFunc        func(context.Context, uuid.UUID) ([]domain.ScannerAgent, error)
	updateFunc      func(context.Context, *domain.ScannerAgent) error
	deleteFunc      func(context.Context, uuid.UUID, uuid.UUID) error
	revokeFunc      func(context.Context, uuid.UUID, uuid.UUID) error
	reenrollFunc    func(context.Context, *domain.ScannerAgent) error
	completionFunc  func(context.Context, uuid.UUID, uuid.UUID, string, uuid.UUID, time.Time) error
	livenessFunc    func(context.Context, uuid.UUID, uuid.UUID, string, domain.AgentStatus, time.Time) error
	stageFunc       func(context.Context, uuid.UUID, uuid.UUID, string, string) error
	promoteFunc     func(context.Context, uuid.UUID, uuid.UUID, string, time.Time) error
}

func (m *mockAgentRepo) Create(c context.Context, a *domain.ScannerAgent) error {
	if m.createFunc != nil {
		return m.createFunc(c, a)
	}
	return nil
}
func (m *mockAgentRepo) GetByID(c context.Context, id, t uuid.UUID) (*domain.ScannerAgent, error) {
	if m.getByIDFunc != nil {
		return m.getByIDFunc(c, id, t)
	}
	return nil, nil
}
func (m *mockAgentRepo) GetByTokenHash(c context.Context, h string) (*domain.ScannerAgent, error) {
	if m.byTokenHashFunc != nil {
		return m.byTokenHashFunc(c, h)
	}
	return nil, nil
}
func (m *mockAgentRepo) List(c context.Context, t uuid.UUID) ([]domain.ScannerAgent, error) {
	if m.listFunc != nil {
		return m.listFunc(c, t)
	}
	return nil, nil
}
func (m *mockAgentRepo) Update(c context.Context, a *domain.ScannerAgent) error {
	if m.updateFunc != nil {
		return m.updateFunc(c, a)
	}
	return nil
}
func (m *mockAgentRepo) UpdateLiveness(c context.Context, id, t uuid.UUID, h string, s domain.AgentStatus, at time.Time) error {
	if m.livenessFunc != nil {
		return m.livenessFunc(c, id, t, h, s, at)
	}
	return nil
}
func (m *mockAgentRepo) RecordJobCompletion(c context.Context, id, t uuid.UUID, h string, j uuid.UUID, at time.Time) error {
	if m.completionFunc != nil {
		return m.completionFunc(c, id, t, h, j, at)
	}
	return nil
}
func (m *mockAgentRepo) Revoke(c context.Context, id, t uuid.UUID) error {
	if m.revokeFunc != nil {
		return m.revokeFunc(c, id, t)
	}
	return nil
}
func (m *mockAgentRepo) Reenroll(c context.Context, a *domain.ScannerAgent) error {
	if m.reenrollFunc != nil {
		return m.reenrollFunc(c, a)
	}
	return nil
}
func (m *mockAgentRepo) StagePendingToken(c context.Context, id, t uuid.UUID, cur, pending string) error {
	if m.stageFunc != nil {
		return m.stageFunc(c, id, t, cur, pending)
	}
	return nil
}
func (m *mockAgentRepo) PromotePendingToken(c context.Context, id, t uuid.UUID, h string, at time.Time) error {
	if m.promoteFunc != nil {
		return m.promoteFunc(c, id, t, h, at)
	}
	return nil
}
func (m *mockAgentRepo) Delete(c context.Context, id, t uuid.UUID) error {
	if m.deleteFunc != nil {
		return m.deleteFunc(c, id, t)
	}
	return nil
}

// mockAssetRepo implements domain.AssetRepository for import tests.
type mockAssetRepo struct {
	created    []*domain.Asset
	createFunc func(context.Context, *domain.Asset) error
}

func (m *mockAssetRepo) Create(c context.Context, a *domain.Asset) error {
	if m.createFunc != nil {
		return m.createFunc(c, a)
	}
	m.created = append(m.created, a)
	return nil
}
func (m *mockAssetRepo) GetByID(context.Context, uuid.UUID, uuid.UUID) (*domain.Asset, error) {
	return nil, nil
}
func (m *mockAssetRepo) List(context.Context, uuid.UUID) ([]domain.Asset, error) { return nil, nil }
func (m *mockAssetRepo) Update(context.Context, *domain.Asset) error             { return nil }
func (m *mockAssetRepo) Delete(context.Context, uuid.UUID, uuid.UUID) error      { return nil }
func (m *mockAssetRepo) CreateSnapshot(context.Context, *domain.AssetSnapshot) error {
	return nil
}
func (m *mockAssetRepo) ListSnapshots(context.Context, uuid.UUID, uuid.UUID) ([]domain.AssetSnapshot, error) {
	return nil, nil
}

// --- helpers ---------------------------------------------------------------

func testKeys() *authpkg.RSAKeys {
	priv, _ := rsa.GenerateKey(rand.Reader, 2048)
	return &authpkg.RSAKeys{PrivateKey: priv, PublicKey: &priv.PublicKey}
}

func testCipher() *CredentialCipher {
	c, _ := NewCredentialCipher([]byte("unit-test-scanner-credential-key-0001"))
	return c
}
