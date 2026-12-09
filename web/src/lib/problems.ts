// What the Health card says about each Host problem. Pure, so it is tested
// on its own.
import type { HostProblem } from "./api";

/** The Host settings cards that fix problems, by the id the API names: all only an Owner's. */
const cards: Record<string, string> = {
  smtp: "Email (SMTP)",
  ytdlp: "yt-dlp updates",
};

/** One line of the Health card: the problem, and a link to the card that fixes it or who can. */
export type ProblemLine = {
  kind: string;
  message: string;
  link: { card: string; text: string } | null;
  note?: string;
};

/** The Health card's lines; owner tells whether the fixing cards are on the page. */
export function problemLines(problems: HostProblem[], owner: boolean): ProblemLine[] {
  return problems.map(({ kind, message, card }) => {
    const title = cards[card] ?? card;
    if (owner) return { kind, message, link: { card, text: `Go to ${title}` } };
    return { kind, message, link: null, note: `An Owner fixes this in ${title}.` };
  });
}
