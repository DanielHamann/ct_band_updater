import { test } from 'node:test';
import assert from 'node:assert/strict';
import { isValidDate, formatDateDE, escHtml, filterPersonsByName, httpUrl } from './helpers.js';

test('isValidDate accepts real dates in DD.MM.YYYY', () => {
  assert.equal(isValidDate('01.01.2027'), true);
  assert.equal(isValidDate('31.12.2026'), true);
  assert.equal(isValidDate('29.02.2028'), true);
});

test('isValidDate rejects other formats', () => {
  for (const s of ['', '1.1.2027', '2027-01-01', '01.01.27', '01/01/2027', ' 01.01.2027', 'abc']) {
    assert.equal(isValidDate(s), false, s);
  }
});

test('isValidDate rejects days and months that do not exist', () => {
  for (const s of ['31.02.2026', '29.02.2026', '31.04.2026', '00.01.2026', '01.13.2026', '01.00.2026', '32.01.2026']) {
    assert.equal(isValidDate(s), false, s);
  }
});

test('formatDateDE pads day and month', () => {
  assert.equal(formatDateDE(new Date(2027, 0, 5)), '05.01.2027');
  assert.equal(formatDateDE(new Date(2026, 11, 31)), '31.12.2026');
});

test('formatDateDE output is accepted by isValidDate', () => {
  assert.equal(isValidDate(formatDateDE(new Date(2028, 1, 29))), true);
});

test('escHtml escapes the HTML meta-characters', () => {
  assert.equal(escHtml(`<a href="x" title='y'>Tom & Jerry</a>`),
    '&lt;a href=&quot;x&quot; title=&#39;y&#39;&gt;Tom &amp; Jerry&lt;/a&gt;');
});

test('escHtml does not double-escape and accepts non-strings', () => {
  assert.equal(escHtml('&amp;'), '&amp;amp;');
  assert.equal(escHtml(42), '42');
});

test('filterPersonsByName matches case-insensitively on part of the name', () => {
  const persons = [
    { id: 1, name: 'Anna Müller' },
    { id: 2, name: 'Bernd Schmidt' },
    { id: 3, name: 'MÜLLER, Clara' },
  ];
  assert.deepEqual(filterPersonsByName(persons, 'müll').map(p => p.id), [1, 3]);
  assert.deepEqual(filterPersonsByName(persons, 'BERND').map(p => p.id), [2]);
  assert.deepEqual(filterPersonsByName(persons, 'xyz'), []);
});

test('filterPersonsByName returns everyone for an empty query', () => {
  const persons = [{ id: 1, name: 'A' }, { id: 2, name: 'B' }];
  assert.deepEqual(filterPersonsByName(persons, ''), persons);
});

test('httpUrl keeps http and https URLs without trailing slash', () => {
  assert.equal(httpUrl('https://example.church.tools/'), 'https://example.church.tools');
  assert.equal(httpUrl('  http://localhost:8080 '), 'http://localhost:8080');
  assert.equal(httpUrl('HTTPS://Example.church.tools'), 'HTTPS://Example.church.tools');
});

test('httpUrl drops every other scheme and empty input', () => {
  for (const s of ['javascript:alert(1)', ' JavaScript:alert(1)', 'data:text/html,x', 'file:///etc/passwd', 'example.church.tools', '', undefined]) {
    assert.equal(httpUrl(s), '', String(s));
  }
});
