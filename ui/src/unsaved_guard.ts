// Copyright 2026 Daniela Petruzalek
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

export interface UnsavedChangesDialogHandle {
  dialog: HTMLDialogElement;
  confirmDiscard(message?: string): Promise<boolean>;
  isOpen(): boolean;
}

/**
 * Creates a top-layer native `<dialog>` asking the user to confirm discarding
 * unsaved settings before closing a dirty modal.
 */
export function createUnsavedChangesDialog(doc: Document = document): UnsavedChangesDialogHandle {
  const dialog = doc.createElement('dialog');
  dialog.className = 'dr-confirm-dialog';
  dialog.setAttribute('aria-labelledby', 'dr-confirm-title');
  dialog.setAttribute('aria-describedby', 'dr-confirm-desc');

  dialog.innerHTML = `
    <div class="dr-confirm-shell">
      <div class="dr-confirm-header">
        <h3 id="dr-confirm-title" class="dr-confirm-title">Unsaved changes</h3>
      </div>
      <p id="dr-confirm-desc" class="dr-confirm-desc">
        Your settings have not been saved. Discard your changes or keep editing?
      </p>
      <div class="dr-confirm-actions">
        <button type="button" class="kit-btn" data-action="confirm-keep-editing">Keep editing</button>
        <button type="button" class="kit-btn dr-confirm-btn-danger" data-action="confirm-discard-changes">Discard changes</button>
      </div>
    </div>
  `;

  doc.body.appendChild(dialog);

  const descEl = dialog.querySelector<HTMLElement>('#dr-confirm-desc')!;
  const keepBtn = dialog.querySelector<HTMLButtonElement>('[data-action="confirm-keep-editing"]')!;
  const discardBtn = dialog.querySelector<HTMLButtonElement>('[data-action="confirm-discard-changes"]')!;

  let activeResolve: ((discard: boolean) => void) | null = null;

  const finish = (discard: boolean): void => {
    const resolve = activeResolve;
    activeResolve = null;
    if (dialog.open) {
      dialog.close();
    }
    resolve?.(discard);
  };

  keepBtn.addEventListener('click', () => finish(false));
  discardBtn.addEventListener('click', () => finish(true));

  // Escape or backdrop click on the confirmation dialog keeps editing safely.
  dialog.addEventListener('cancel', (ev) => {
    ev.preventDefault();
    finish(false);
  });
  dialog.addEventListener('click', (ev) => {
    const shell = dialog.querySelector<HTMLElement>('.dr-confirm-shell');
    if (!shell) return;
    if (ev.clientX === 0 && ev.clientY === 0) return;
    const rect = shell.getBoundingClientRect();
    const outside =
      ev.clientX < rect.left ||
      ev.clientX > rect.right ||
      ev.clientY < rect.top ||
      ev.clientY > rect.bottom;
    if (outside) {
      finish(false);
    }
  });

  return {
    dialog,
    isOpen: () => dialog.open,
    confirmDiscard(message?: string): Promise<boolean> {
      if (activeResolve) {
        return Promise.resolve(false);
      }
      descEl.textContent =
        message || 'Your settings have not been saved. Discard your changes or keep editing?';
      return new Promise<boolean>((resolve) => {
        activeResolve = resolve;
        if (!dialog.open) {
          dialog.showModal();
        }
        keepBtn.focus();
      });
    },
  };
}

export interface DirtyCloseGuardOptions {
  dialog: HTMLDialogElement;
  shellSelector: string;
  closeButtonSelector: string;
  confirmDialog: UnsavedChangesDialogHandle;
  confirmMessage?: string;
  isDirty: () => boolean;
  onDiscard: () => void;
  closeNow: () => void;
}

export interface DirtyCloseGuardHandle {
  requestClose(): void;
}

/**
 * Intercepts all close triggers (close button, backdrop click, Escape, and
 * programmatic Cancel) on a native `<dialog>` and prompts when unsaved edits exist.
 */
export function attachDirtyCloseGuard(opts: DirtyCloseGuardOptions): DirtyCloseGuardHandle {
  const { dialog, confirmDialog } = opts;

  let prompting = false;

  const requestClose = (): void => {
    if (!dialog.open || prompting) return;
    if (!opts.isDirty()) {
      opts.closeNow();
      return;
    }
    prompting = true;
    void confirmDialog.confirmDiscard(opts.confirmMessage).then((discard) => {
      prompting = false;
      if (!discard) {
        return;
      }
      opts.onDiscard();
      opts.closeNow();
    });
  };

  // 1. Escape key (`cancel` event)
  dialog.addEventListener(
    'cancel',
    (ev) => {
      if (!opts.isDirty()) {
        return;
      }
      ev.preventDefault();
      ev.stopImmediatePropagation();
      requestClose();
    },
    true,
  );

  // 2. Header close / cancel button (`click` in capture phase)
  const closeBtn = dialog.querySelector<HTMLElement>(opts.closeButtonSelector);
  closeBtn?.addEventListener(
    'click',
    (ev) => {
      if (!opts.isDirty()) {
        return;
      }
      ev.preventDefault();
      ev.stopImmediatePropagation();
      requestClose();
    },
    true,
  );

  // 3. Backdrop click (outside dialog shell rect) in capture phase
  dialog.addEventListener(
    'click',
    (ev) => {
      if (!dialog.open) return;
      if (ev.clientX === 0 && ev.clientY === 0) return;
      const shell = dialog.querySelector<HTMLElement>(opts.shellSelector);
      if (!shell) return;
      const rect = shell.getBoundingClientRect();
      const outside =
        ev.clientX < rect.left ||
        ev.clientX > rect.right ||
        ev.clientY < rect.top ||
        ev.clientY > rect.bottom;
      if (!outside) return;
      ev.preventDefault();
      ev.stopImmediatePropagation();
      requestClose();
    },
    true,
  );

  return { requestClose };
}
