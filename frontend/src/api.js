async function getJSON(url) {
  const res = await fetch(url);
  if (!res.ok) {
    const text = await res.text();
    const err = new Error(text || res.statusText);
    err.status = res.status;
    throw err;
  }
  return res.json();
}

export function getSession() {
  return getJSON("/api/v1/session");
}

export function getDays() {
  return getJSON("/api/v1/days");
}

export function getSummary(id) {
  return getJSON(`/api/v1/day/${encodeURIComponent(id)}/summary`);
}

export function getEvents(id, params) {
  const q = new URLSearchParams(params);
  return getJSON(`/api/v1/day/${encodeURIComponent(id)}/events?${q}`);
}

export function getSeries(id) {
  return getJSON(`/api/v1/day/${encodeURIComponent(id)}/series?max=280`);
}
