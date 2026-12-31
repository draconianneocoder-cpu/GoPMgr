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
  const scopes = Array.from({ length: 6 }, (_, i) => i + ': ' + '€'.repeat(480_000));
  for (let i = 0; i < scopes.length; i++) {
    await App.NewDocument('charter_word', 'Queue charter ' + i);
  }
  const target = document.body.appendChild(document.createElement('div'));
  const composer = mount(ReportComposer, { target });
  const button = (text: string) => Array.from(target.querySelectorAll('button'))
    .find(b => b.textContent?.trim() === text);
  const intros = () => target.querySelectorAll<HTMLInputElement>('input[placeholder^="Section intro"]');
  const alert = () => target.querySelector<HTMLElement>('[role="alert"]');
  try {
    await until('missing charter', () => !!button('Add →'));
    button('Add →')!.click();
    await until('missing section intro', () => intros().length === 1);
    function matches(expected: string[]) {
      const fields = intros();
      return fields.length === expected.length && expected.every((value, i) => fields[i].value === value);
    }
    function setIntro(value: string, index = 0) {
      const field = intros()[index];
      field.value = value;
      field.dispatchEvent(new Event('input', { bubbles: true }));
    }
    setIntro('Keep this scope');

    // Leave no bytes for the composer while the parent holds the shared turn.
    const waiting = nextState(['schedule_audit']);
    const audit = App.AuditSchedule('missing', '', 'a'.repeat(8 * 1024 * 1024 - 7))
      .then(() => 'unexpected success', error => String(error));
    await waiting;
    const check = button('Run preflight')!;
    async function expectRefusal(message: string, expected: string[]) {
      check.click();
      await until('missing guidance: ' + message, () => !!alert()?.innerText.includes(message));
      if (!alert()!.offsetHeight || alert()!.scrollWidth > alert()!.clientWidth ||
          !matches(expected) || check.disabled) {
        throw new Error('refusal hid guidance, lost input or disabled retry');
      }
    }

    async function retryAndStop(expected: string[]) {
      const retry = nextState(['report_check']);
      check.click();
      await retry;
      if (alert() || !check.disabled) throw new Error('stale refusal or duplicate check enabled');
      const stopped = nextState([]);
      await Promise.all([App.StopWaitingWork('report_check'), stopped]);
      await until('missing preflight cancellation', () => !!alert()?.innerText.includes('you stopped waiting'));
      if (!matches(expected) || check.disabled) throw new Error('cannot resume after stop');
    }

    await expectRefusal('Try again after another task starts or is cancelled.', ['Keep this scope']);
    const idle = nextState([]);
    await Promise.all([App.StopWaitingWork('schedule_audit'), idle]);
    if (!(await audit).includes('you stopped waiting')) throw new Error('audit did not stop');
    await retryAndStop(['Keep this scope']);

    // Stay below WebKit's single-field limit while exceeding 8 MiB in UTF-8.
    for (let count = 2; count <= scopes.length; count++) {
      button('Add →')!.click();
      await until('missing additional section', () => intros().length === count);
    }
    scopes.forEach(setIntro);
    if (!matches(scopes)) throw new Error('section text truncated before preflight');
    await expectRefusal('This request exceeds the 8 MiB input limit. Reduce its size and try again.', scopes);
    scopes[0] = 'Reduced scope';
    setIntro(scopes[0]);
    await until('editing left stale size guidance', () => !alert());
    await retryAndStop(scopes);
  } finally {
    await unmount(composer);
    target.remove();
  }
}
