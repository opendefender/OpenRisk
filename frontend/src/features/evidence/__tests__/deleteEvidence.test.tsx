// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
//
// Deleting evidence asks first and can be undone (#1178).
//
// The server is mocked at the service boundary, and the toast at the hook
// boundary, so the test can press the toast's Undo the way a user would.

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, screen, waitFor, fireEvent, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

import { useUIStore } from '../../../store/uiStore';
import type { Evidence, EvidenceControlRef } from '../../../types/evidence';

vi.mock('../../../services/evidenceService', async () => {
  const actual = await vi.importActual<typeof import('../../../services/evidenceService')>(
    '../../../services/evidenceService',
  );
  return {
    ...actual,
    evidenceService: { remove: vi.fn(), restore: vi.fn() },
  };
});

const toastSuccess = vi.fn();
const toastError = vi.fn();
vi.mock('../../../hooks/useToast', () => ({
  useToast: () => ({ success: toastSuccess, error: toastError, warning: vi.fn(), info: vi.fn() }),
}));

import { evidenceService } from '../../../services/evidenceService';
import { DeleteEvidenceDialog } from '../DeleteEvidenceDialog';
import { MAX_LISTED_CONTROLS } from '../evidenceMeta';

const remove = vi.mocked(evidenceService.remove);
const restore = vi.mocked(evidenceService.restore);

function control(i: number): EvidenceControlRef {
  return {
    control_id: `c${i}`,
    reference_code: `A.5.${i}`,
    name: `Control ${i}`,
    framework_id: 'fw',
    framework_name: 'ISO/IEC 27001',
  };
}

function evidence(controls: EvidenceControlRef[]): Evidence {
  return {
    id: '7c1d2e3f-4a5b-4c6d-8e7f-9a0b1c2d3e4f',
    title: 'Pentest report 2026',
    control_ids: controls.map((c) => c.control_id),
    controls,
  } as Evidence;
}

function renderDialog(e: Evidence | null, onClose = vi.fn()) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const utils = render(
    <QueryClientProvider client={client}>
      <DeleteEvidenceDialog evidence={e} onClose={onClose} />
    </QueryClientProvider>,
  );
  return { ...utils, onClose };
}

/** The action the "Evidence deleted" toast carries. */
function undoAction(): { label: string; onClick: () => void } {
  const call = toastSuccess.mock.calls.find(([msg]) => msg === 'Evidence deleted');
  expect(call, 'the delete must be followed by a toast').toBeDefined();
  return call![1].action;
}

beforeEach(() => {
  useUIStore.setState({ lang: 'en' });
  remove.mockReset();
  restore.mockReset();
  toastSuccess.mockReset();
  toastError.mockReset();
});

afterEach(() => {
  useUIStore.setState({ lang: 'fr' });
});

describe('DeleteEvidenceDialog (#1178)', () => {
  it('asks before deleting and says how many controls lose the evidence', () => {
    renderDialog(evidence([control(1), control(2)]));

    const dialog = screen.getByRole('dialog', { name: 'Delete this evidence?' });
    expect(within(dialog).getByText(/2 controls will lose this evidence/)).toBeInTheDocument();
    expect(within(dialog).getByText('A.5.1 Control 1')).toBeInTheDocument();
    expect(within(dialog).getByText('A.5.2 Control 2')).toBeInTheDocument();
    expect(remove).not.toHaveBeenCalled();
  });

  it('names a few controls and counts the rest', () => {
    const many = Array.from({ length: MAX_LISTED_CONTROLS + 3 }, (_, i) => control(i + 1));
    renderDialog(evidence(many));

    const dialog = screen.getByRole('dialog');
    expect(
      within(dialog).getByText(`${many.length} controls will lose this evidence`, { exact: false }),
    ).toBeInTheDocument();
    expect(within(dialog).getByText('Other controls')).toBeInTheDocument();
    expect(within(dialog).getByText('3')).toBeInTheDocument();
    const unlisted = MAX_LISTED_CONTROLS + 1;
    expect(within(dialog).queryByText(`A.5.${unlisted} Control ${unlisted}`)).toBeNull();
  });

  it('says so when no control relies on the evidence', () => {
    renderDialog(evidence([]));
    expect(screen.getByText(/No control relies on this evidence/)).toBeInTheDocument();
  });

  it('cancelling deletes nothing', () => {
    const { onClose } = renderDialog(evidence([control(1)]));
    // The dialog's close button and its footer button both read "Cancel".
    fireEvent.click(screen.getAllByRole('button', { name: 'Cancel' })[0]);
    expect(onClose).toHaveBeenCalled();
    expect(remove).not.toHaveBeenCalled();
  });

  it('deletes on confirm, then Undo restores the evidence with its controls', async () => {
    remove.mockResolvedValue(undefined);
    const ev = evidence([control(1), control(2)]);
    restore.mockResolvedValue(ev);
    const { onClose } = renderDialog(ev);

    fireEvent.click(screen.getByRole('button', { name: 'Delete evidence' }));

    await waitFor(() => expect(remove).toHaveBeenCalledWith(ev.id));
    await waitFor(() => expect(onClose).toHaveBeenCalled());
    const [, options] = toastSuccess.mock.calls.find(([msg]) => msg === 'Evidence deleted')!;
    expect(options.description).toBe('2 controls no longer rely on it.');

    const action = undoAction();
    expect(action.label).toBe('Undo');
    action.onClick();

    await waitFor(() => expect(restore).toHaveBeenCalledWith(ev.id));
    await waitFor(() => expect(toastSuccess).toHaveBeenCalledWith('Evidence restored'));
    expect(toastError).not.toHaveBeenCalled();
  });

  it('reports a failed Undo instead of claiming the evidence is back', async () => {
    remove.mockResolvedValue(undefined);
    restore.mockRejectedValue(new Error('500'));
    renderDialog(evidence([control(1)]));

    fireEvent.click(screen.getByRole('button', { name: 'Delete evidence' }));
    await waitFor(() => expect(remove).toHaveBeenCalled());
    undoAction().onClick();

    await waitFor(() =>
      expect(toastError).toHaveBeenCalledWith('The evidence could not be restored'),
    );
    expect(toastSuccess).not.toHaveBeenCalledWith('Evidence restored');
  });

  it('keeps the dialog open and says so when the delete fails', async () => {
    remove.mockRejectedValue(new Error('500'));
    const { onClose } = renderDialog(evidence([control(1)]));

    fireEvent.click(screen.getByRole('button', { name: 'Delete evidence' }));

    await waitFor(() =>
      expect(toastError).toHaveBeenCalledWith('The evidence could not be deleted'),
    );
    expect(onClose).not.toHaveBeenCalled();
    expect(toastSuccess).not.toHaveBeenCalled();
  });

  it('stays closed without an artifact', () => {
    renderDialog(null);
    expect(screen.queryByRole('dialog')).toBeNull();
  });
});
