// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { mount, unmount } from 'svelte';
import ReportComposer from './src/lib/components/documents/ReportComposer.svelte';
import { App } from './bindings/gopmgr/internal/desktop/index';
import './src/app.css';

function until(description: string, ready: () => boolean) {
  return new Promise<void>((resolve, reject) => {
    const observer = new MutationObserver(check);
    const timer = setTimeout(() => {
      observer.disconnect();
      reject(new Error(description));
    }, 5000);
    function check() {
      if (!ready()) return;
      clearTimeout(timer);
      observer.disconnect();
      resolve();
    }
    observer.observe(document.body, { childList: true, subtree: true, characterData: true });
    check();
  });
}

export async function checkComposer(nextState: (expected: string[]) => Promise<void>) {
  await App.NewDocument('charter_word', 'Queue charter');
  const target = document.body.appendChild(document.createElement('div'));
  const composer = mount(ReportComposer, { target });
  const button = (text: string) => Array.from(target.querySelectorAll('button'))
    .find(b => b.textContent?.trim() === text);
  const intro = () => target.querySelector<HTMLInputElement>('input[placeholder^="Section intro"]');
  const alert = () => target.querySelector<HTMLElement>('[role="alert"]');
  try {
    await until('missing charter', () => !!button('Add →'));
    button('Add →')!.click();
    await until('missing section intro', () => !!intro());
    const field = intro()!;
    field.value = 'Keep this scope';
    field.dispatchEvent(new Event('input', { bubbles: true }));

    // Leave no bytes for the composer while the parent holds the shared turn.
    const waiting = nextState(['schedule_audit']);
    const audit = App.AuditSchedule('missing', '', 'a'.repeat(8 * 1024 * 1024 - 7))
      .then(() => 'unexpected success', error => String(error));
    await waiting;
    const check = button('Run preflight')!;
    check.click();
    await until('missing preflight retry guidance', () =>
      !!alert()?.innerText.includes('Try again after another task starts or is cancelled.'));
    if (!alert()!.offsetHeight || alert()!.scrollWidth > alert()!.clientWidth ||
        intro()?.value !== 'Keep this scope' || check.disabled) {
      throw new Error('refusal hid guidance, lost input or disabled retry');
    }

    const idle = nextState([]);
    await Promise.all([App.StopWaitingWork('schedule_audit'), idle]);
    if (!(await audit).includes('you stopped waiting')) throw new Error('audit did not stop');
    const retry = nextState(['report_check']);
    check.click();
    await retry;
    if (alert() || !check.disabled) throw new Error('stale refusal or duplicate check enabled');
    const stopped = nextState([]);
    await Promise.all([App.StopWaitingWork('report_check'), stopped]);
    await until('missing preflight cancellation', () => !!alert()?.innerText.includes('you stopped waiting'));
    if (intro()?.value !== 'Keep this scope' || check.disabled) throw new Error('cannot resume after stop');
  } finally {
    await unmount(composer);
    target.remove();
  }
}
