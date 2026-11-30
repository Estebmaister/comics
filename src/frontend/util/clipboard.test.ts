import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';

import { copyToClipboard } from './clipboard';

const setClipboard = (value: unknown) => {
  Object.defineProperty(navigator, 'clipboard', {
    value,
    configurable: true,
    writable: true,
  });
};

describe('copyToClipboard', () => {
  let execCommand: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    execCommand = vi.fn(() => true);
    Object.defineProperty(document, 'execCommand', {
      value: execCommand,
      configurable: true,
      writable: true,
    });
  });

  afterEach(() => {
    setClipboard(undefined);
    document.body.innerHTML = '';
  });

  test('uses the async clipboard API on secure contexts', async () => {
    const writeText = vi.fn(() => Promise.resolve());
    setClipboard({ writeText });

    await expect(copyToClipboard('15816')).resolves.toBe(true);

    expect(writeText).toHaveBeenCalledWith('15816');
    expect(execCommand).not.toHaveBeenCalled();
  });

  test('falls back to execCommand when the clipboard API is missing (plain http)', async () => {
    setClipboard(undefined);
    let copiedValue = '';
    execCommand.mockImplementation(() => {
      copiedValue = (document.activeElement as HTMLTextAreaElement).value;
      return true;
    });

    await expect(copyToClipboard('15816')).resolves.toBe(true);

    expect(execCommand).toHaveBeenCalledWith('copy');
    expect(copiedValue).toBe('15816');
    expect(document.querySelector('textarea')).toBeNull();
  });

  test('falls back to execCommand when the async clipboard write is rejected', async () => {
    setClipboard({ writeText: vi.fn(() => Promise.reject(new Error('denied'))) });

    await expect(copyToClipboard('42')).resolves.toBe(true);

    expect(execCommand).toHaveBeenCalledWith('copy');
  });

  test('reports failure and cleans up when no copy method works', async () => {
    setClipboard(undefined);
    execCommand.mockImplementation(() => false);

    await expect(copyToClipboard('7')).resolves.toBe(false);

    expect(document.querySelector('textarea')).toBeNull();
  });

  test('restores focus to the previously focused element', async () => {
    setClipboard(undefined);
    const button = document.createElement('button');
    document.body.appendChild(button);
    button.focus();

    await copyToClipboard('9');

    expect(document.activeElement).toBe(button);
  });
});
