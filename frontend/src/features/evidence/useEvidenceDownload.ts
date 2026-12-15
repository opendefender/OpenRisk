// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
// This program is free software: you can redistribute it and/or modify it under
// the terms of the GNU Affero General Public License v3.0 (see LICENSE).

import { useCallback, useState } from 'react';
import { evidenceService } from '../../services/evidenceService';
import { apiErrorCode, EVIDENCE_INTEGRITY_MISMATCH } from '../../lib/apiError';
import type { EvidenceDownloadIntegrity } from '../../types/evidence';

/** Hand a blob to the browser as a file. Revoked on the next tick, not synchronously. */
export function saveBlob(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 0);
}

/**
 * Where a download stands.
 *
 * 'integrity_mismatch' is its own state, not a flavour of 'error': the server
 * refused the bytes because they no longer match their fingerprint, which is a
 * finding for an auditor, not a network hiccup to retry.
 */
export type EvidenceDownloadState =
  | { kind: 'idle' }
  | { kind: 'pending' }
  | { kind: 'done'; integrity: EvidenceDownloadIntegrity | null }
  | { kind: 'integrity_mismatch' }
  | { kind: 'error' };

export function useEvidenceDownload() {
  const [state, setState] = useState<EvidenceDownloadState>({ kind: 'idle' });

  const download = useCallback(async (id: string, filename: string) => {
    setState({ kind: 'pending' });
    try {
      const { blob, integrity } = await evidenceService.download(id);
      saveBlob(blob, filename);
      setState({ kind: 'done', integrity });
    } catch (err) {
      const code = await apiErrorCode(err);
      setState(
        code === EVIDENCE_INTEGRITY_MISMATCH ? { kind: 'integrity_mismatch' } : { kind: 'error' },
      );
    }
  }, []);

  const reset = useCallback(() => setState({ kind: 'idle' }), []);

  return { state, download, reset };
}
