export const preview = false;

export async function api(path, method = "GET", body) {
  const opts = {
    method,
    credentials: "same-origin",
    headers: { Accept: "application/json" },
  };
  if (method !== "GET") {
    opts.headers["X-Temu-Request"] = "1";
    opts.headers["Content-Type"] = "application/json";
    opts.body = JSON.stringify(body ?? {});
  }
  let r;
  try {
    r = await fetch("/api/" + path, opts);
  } catch {
    throw new Error("Koneksi terputus. Silakan coba lagi.");
  }
  let data;
  try {
    data = await r.json();
  } catch {
    throw new Error("Respons server belum tersedia. Coba lagi.");
  }
  if (!r.ok) {
    const err = new Error(data.error || "Permintaan belum berhasil.");
    err.status = r.status;
    throw err;
  }
  return data;
}
