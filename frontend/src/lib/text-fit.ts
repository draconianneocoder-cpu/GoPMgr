// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// Text in a drawing neither wraps nor clips itself. These estimates err on the
// wide side, so that text judged to fit does fit, whatever the font.
function emWidth(char: string): number {
  if (/[ .,:;'|!iljtfrI()[\]-]/.test(char)) return 0.4;
  if (/[mwMW@%…]/.test(char)) return 0.95;
  if (/[A-Z]/.test(char)) return 0.72;
  return char.codePointAt(0)! < 0x2e80 ? 0.6 : 1.1;
}

export function textWidth(text: string, fontSize: number): number {
  let width = 0;
  for (const char of text) width += emWidth(char);
  return width * fontSize;
}

// fitText returns the text, or as much of it as fits with an ellipsis.
export function fitText(text: string, maxWidth: number, fontSize: number): string {
  if (textWidth(text, fontSize) <= maxWidth) return text;
  const room = maxWidth / fontSize - emWidth('…');
  let kept = '';
  let width = 0;
  for (const char of text) {
    width += emWidth(char);
    if (width > room) break;
    kept += char;
  }
  return `${kept.trimEnd()}…`;
}
