// What the Health card says about each Host problem. Pure, so it is tested
// on its own.
import type { HostProblem } from "./api";

/** A Host settings card that fixes problems, by its element id, which the API names. */
export type Card = "smtp" | "ytdlp";

/** The titles of the cards that fix problems: all only an Owner's. */
const cards: Record<Card, string> = {
  smtp: "Email (SMTP)",
  ytdlp: "yt-dlp updates",
};

/** One line of the Health card: the problem, and a link to the card that fixes it or who can. */
export type ProblemLine = {
  kind: string;
  message: string;
  link: { card: Card; text: string } | null;
  note?: string;
};

/** The Health card's lines; owner tells whether the fixing cards are on the page. */
export function problemLines(problems: HostProblem[], owner: boolean): ProblemLine[] {
  return problems.map(({ kind, message, card }) => {
    const title = cards[card];
    if (owner) return { kind, message, link: { card, text: `Go to ${title}` } };
    return { kind, message, link: null, note: `An Owner fixes this in ${title}.` };
  });
}
