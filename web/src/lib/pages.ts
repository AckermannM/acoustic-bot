// The pages of the web UI, as the sidebar lists them and the breadcrumbs
// name them.
import DiscIcon from "@lucide/svelte/icons/disc-3";
import FileInputIcon from "@lucide/svelte/icons/file-input";
import FingerprintIcon from "@lucide/svelte/icons/fingerprint";
import InfoIcon from "@lucide/svelte/icons/info";
import HouseWifiIcon from "@lucide/svelte/icons/house-wifi";
import LibraryIcon from "@lucide/svelte/icons/library";
import ListOrderedIcon from "@lucide/svelte/icons/list-ordered";
import ListMusicIcon from "@lucide/svelte/icons/list-music";
import SettingsIcon from "@lucide/svelte/icons/settings";
import ShieldIcon from "@lucide/svelte/icons/shield";
import ScrollTextIcon from "@lucide/svelte/icons/scroll-text";
import UserIcon from "@lucide/svelte/icons/user";
import UsersIcon from "@lucide/svelte/icons/users";

export type Page =
  | "instance"
  | "queue"
  | "library"
  | "playlists"
  | "users"
  | "roles"
  | "activity"
  | "settings"
  | "egresses"
  | "import"
  | "account"
  | "voice"
  | "about";

export type PageInfo = {
  page: Page;
  title: string;
  /** The section it belongs to, the first breadcrumb. */
  section: string;
  icon: typeof DiscIcon;
  /** The Host-wide Permission it needs, if any. */
  needs?: string;
  /** Whether only an Owner may open it, whatever their Grants. */
  ownerOnly?: boolean;
  /** The Feature switch it belongs to, if any: while off, no one may open it. */
  feature?: string;
};

/** Which Feature switches are on, by key; a switch not listed counts as on. */
export type Features = Record<string, boolean>;

export const pages: PageInfo[] = [
  { page: "instance", title: "Instance", section: "Music", icon: DiscIcon },
  { page: "queue", title: "Queue", section: "Music", icon: ListOrderedIcon },
  { page: "library", title: "Library", section: "Music", icon: LibraryIcon, needs: "library.view" },
  { page: "playlists", title: "Playlists", section: "Music", icon: ListMusicIcon, needs: "library.view" },
  { page: "users", title: "Users", section: "Administration", icon: UsersIcon, needs: "users.manage" },
  { page: "roles", title: "Roles & Grants", section: "Administration", icon: ShieldIcon, needs: "roles.manage" },
  { page: "activity", title: "Activity log", section: "Administration", icon: ScrollTextIcon, needs: "users.manage" },
  { page: "settings", title: "Host settings", section: "Administration", icon: SettingsIcon, needs: "host.settings" },
  { page: "egresses", title: "Egresses", section: "Administration", icon: HouseWifiIcon, needs: "egress.pair", feature: "egress" },
  { page: "import", title: "SinusBot import", section: "Administration", icon: FileInputIcon, ownerOnly: true },
  { page: "account", title: "Account", section: "Profile", icon: UserIcon },
  { page: "voice", title: "Voice identities", section: "Profile", icon: FingerprintIcon },
  { page: "about", title: "About", section: "Help", icon: InfoIcon },
];

/** The pages under the User's own menu. */
export const profilePages = pages.filter((p) => p.section === "Profile");

/** Whether someone signed in may open a page, with the Feature switches as features says. */
export const mayOpen = (
  p: PageInfo,
  s: { user: { owner: boolean }; permissions: string[] },
  features: Features = {},
) =>
  (!p.feature || features[p.feature] !== false) &&
  (!p.ownerOnly || s.user.owner) &&
  (!p.needs || s.permissions.includes(p.needs));

export const pageInfo = (p: Page) => pages.find((x) => x.page === p) ?? pages[0];

