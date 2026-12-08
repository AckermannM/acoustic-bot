// The links the Host hands out with a one-time token in them: invites,
// password resets and email confirmations. The token is in the fragment,
// so it never reaches a server log or a Referer header. Keep the paths in
// step with internal/server (invites.go, reset.go, email.go) and
// internal/chat.

export type TokenKind = "invite" | "reset" | "confirmEmail";

const paths: Record<TokenKind, string> = {
  invite: "/invite",
  reset: "/reset-password",
  confirmEmail: "/confirm-email",
};

export type TokenLink = { kind: TokenKind; token: string };

/** The token link a URL's path and fragment make, or null. */
export function tokenLink(pathname: string, hash: string): TokenLink | null {
  const path = pathname.replace(/\/$/, "");
  const kind = (Object.keys(paths) as TokenKind[]).find((k) => paths[k] === path);
  const token = hash.replace(/^#/, "");
  return kind && token ? { kind, token } : null;
}

/** The link for a token, on the web UI at origin. */
export const tokenUrl = (origin: string, kind: TokenKind, token: string) => `${origin}${paths[kind]}#${token}`;
