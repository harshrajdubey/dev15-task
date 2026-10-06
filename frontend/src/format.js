export function rupees(paise) {
  const n = Number(paise);
  const v = Number.isFinite(n) ? n : 0;
  const sign = v < 0 ? "-" : "";
  const abs = Math.abs(v);
  const whole = Math.floor(abs / 100);
  const frac = String(abs % 100).padStart(2, "0");
  return sign + "₹" + whole.toLocaleString("en-IN") + "." + frac;
}

export function count(n) {
  const v = Number(n);
  if (!Number.isFinite(v)) return "0";
  return v.toLocaleString("en-IN");
}

export function num(v) {
  const n = Number(v);
  return Number.isFinite(n) ? n : 0;
}
