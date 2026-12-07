// The web UI's only way to the Host: everything goes through /api/v1.

export type About = {
  name: string;
  version: string;
  licence: string;
  sourceUrl: string;
};

async function get<T>(path: string): Promise<T> {
  const res = await fetch(`/api/v1${path}`, { headers: { Accept: "application/json" } });
  if (!res.ok) throw new Error(`GET /api/v1${path}: ${res.status} ${res.statusText}`);
  return (await res.json()) as T;
}

export const getAbout = () => get<About>("/about");
