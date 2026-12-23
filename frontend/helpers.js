// Pure helpers of the frontend, without DOM access. Tested by helpers.test.js
// (node --test frontend/).

// isValidDate reports whether s is a date that exists, written as DD.MM.YYYY.
export function isValidDate(s) {
  const m = /^(\d{2})\.(\d{2})\.(\d{4})$/.exec(s);
  if (!m) return false;
  const [day, month, year] = [Number(m[1]), Number(m[2]), Number(m[3])];
  const d = new Date(year, month - 1, day);
  return d.getFullYear() === year && d.getMonth() === month - 1 && d.getDate() === day;
}

// formatDateDE writes d as DD.MM.YYYY.
export function formatDateDE(d) {
  return `${String(d.getDate()).padStart(2, '0')}.${String(d.getMonth() + 1).padStart(2, '0')}.${d.getFullYear()}`;
}

// escHtml escapes s for use in HTML text and attribute values.
export function escHtml(s) {
  return String(s)
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

// filterPersonsByName returns the persons whose name contains query, ignoring case.
export function filterPersonsByName(persons, query) {
  const q = query.toLowerCase();
  return persons.filter(p => p.name.toLowerCase().includes(q));
}

// httpUrl returns url without surrounding space and trailing slash if it is an
// http or https URL, else ''. Keeps javascript: and other schemes out of links.
export function httpUrl(url) {
  const u = String(url ?? '').trim().replace(/\/$/, '');
  return /^https?:\/\//i.test(u) ? u : '';
}
