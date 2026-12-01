import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { storeAccessToken } from './AuthHelpers';
import { normalizeTitlesField, patchComic } from './comicUpdate';

beforeEach(() => {
  sessionStorage.clear();
  storeAccessToken('admin-access-token');
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
    ok: true,
    status: 200,
    headers: new Headers({ 'content-type': 'application/json' }),
    json: () => Promise.resolve({ id: 7, titles: ['Kept'] }),
    text: () => Promise.resolve(''),
  }));
});

afterEach(() => {
  sessionStorage.clear();
  vi.unstubAllGlobals();
});

test('normalizeTitlesField turns the edit form pipe string into a clean array', () => {
  expect(normalizeTitlesField({
    id: 1,
    titles: 'The former strongest hero lives as a side character',
  })).toEqual({
    id: 1,
    titles: ['The former strongest hero lives as a side character'],
  });
  expect(normalizeTitlesField({ titles: ' One | Two ||  ' }).titles).toEqual(['One', 'Two']);
});

test('normalizeTitlesField leaves arrays and payloads without titles alone', () => {
  const withArray = { titles: ['A', 'B'] };
  expect(normalizeTitlesField(withArray)).toBe(withArray);
  const withoutTitles = { rating: 3 };
  expect(normalizeTitlesField(withoutTitles)).toBe(withoutTitles);
});

test('patchComic sends titles as an array even when the form stored a string', async () => {
  const result = await patchComic(
    7,
    { titles: 'Kept|Another', rating: 2 },
    'https://api.example.test',
  );

  expect(result.ok).toBe(true);
  const [, init] = vi.mocked(fetch).mock.calls[0];
  expect(JSON.parse(String(init?.body))).toEqual({ titles: ['Kept', 'Another'], rating: 2 });
});
