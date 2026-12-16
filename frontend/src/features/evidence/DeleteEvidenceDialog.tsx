// Copyright (c) 2026 OpenDefender Contributors
// SPDX-License-Identifier: AGPL-3.0-only
//
// Deleting an artifact (#1178).
//
// One artifact backs many controls, so a single click used to strip proof from
// every one of them with no warning. The delete now asks first, saying how many
// controls lose this evidence, and the toast that follows offers Undo, which
// brings the artifact back with all its control links. The server keeps the
// file and the links while the artifact is in the bin, so Undo stays available
// for as long as the toast is up rather than for a fixed few seconds.

import { useToast } from '../../hooks/useToast';
import { useUIStore } from '../../store/uiStore';
import { ImpactDialog, type ImpactItem } from '../../shared/ImpactDialog';
import { useDeleteEvidence, useRestoreEvidence } from './useEvidence';
import { MAX_LISTED_CONTROLS, controlCount } from './evidenceMeta';
import type { Evidence } from '../../types/evidence';

interface DeleteEvidenceDialogProps {
  /** The artifact to delete; null keeps the dialog closed. */
  evidence: Evidence | null;
  onClose: () => void;
}

export function DeleteEvidenceDialog({ evidence, onClose }: DeleteEvidenceDialogProps) {
  const lang = useUIStore((s) => s.lang);
  const tr = (fr: string, en: string) => (lang === 'fr' ? fr : en);
  const toast = useToast();
  const remove = useDeleteEvidence();
  const restore = useRestoreEvidence();

  const count = evidence ? controlCount(evidence) : 0;

  const undoHint = tr('Vous pourrez annuler juste après.', 'You can undo right after.');
  const description =
    count === 0
      ? tr("Aucun contrôle ne s'appuie sur cette preuve.", 'No control relies on this evidence.')
      : count === 1
        ? tr(
            '1 contrôle perdra cette preuve et pourra redevenir non couvert.',
            '1 control will lose this evidence and may show as uncovered again.',
          )
        : tr(
            `${count} contrôles perdront cette preuve et pourront redevenir non couverts.`,
            `${count} controls will lose this evidence and may show as uncovered again.`,
          );

  const impacts: ImpactItem[] = [];
  if (evidence && count > 0) {
    const named = (evidence.controls ?? []).slice(0, MAX_LISTED_CONTROLS);
    for (const c of named) {
      impacts.push({
        label: [c.reference_code, c.name].filter(Boolean).join(' '),
        detail: c.framework_name || undefined,
      });
    }
    const rest = count - named.length;
    if (rest > 0) {
      impacts.push({
        label:
          named.length === 0
            ? tr('Contrôles qui perdent cette preuve', 'Controls that lose this evidence')
            : tr('Autres contrôles', 'Other controls'),
        detail: String(rest),
      });
    }
  }

  function undo(id: string) {
    restore(id).then(
      () => toast.success(tr('Preuve restaurée', 'Evidence restored')),
      () =>
        toast.error(
          tr("La preuve n'a pas pu être restaurée", 'The evidence could not be restored'),
        ),
    );
  }

  function confirm() {
    if (!evidence) return;
    const { id } = evidence;
    const lost = count;
    remove.mutate(id, {
      onSuccess: () => {
        onClose();
        toast.success(tr('Preuve supprimée', 'Evidence deleted'), {
          description:
            lost === 0
              ? undefined
              : lost === 1
                ? tr("1 contrôle ne s'appuie plus dessus.", '1 control no longer relies on it.')
                : tr(
                    `${lost} contrôles ne s'appuient plus dessus.`,
                    `${lost} controls no longer rely on it.`,
                  ),
          // With an action the toast stays until dismissed (useToast, WCAG
          // 2.2.1), so Undo is never on a timer shorter than another register's.
          action: { label: tr('Annuler', 'Undo'), onClick: () => undo(id) },
        });
      },
      onError: () =>
        toast.error(tr("La preuve n'a pas pu être supprimée", 'The evidence could not be deleted')),
    });
  }

  return (
    <ImpactDialog
      open={evidence !== null}
      title={tr('Supprimer cette preuve ?', 'Delete this evidence?')}
      subject={evidence?.title ?? ''}
      description={`${description} ${undoHint}`}
      impacts={impacts}
      confirmLabel={tr('Supprimer la preuve', 'Delete evidence')}
      cancelLabel={tr('Annuler', 'Cancel')}
      loading={remove.isPending}
      onConfirm={confirm}
      onClose={onClose}
    />
  );
}
