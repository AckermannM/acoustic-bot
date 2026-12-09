// The pages of the web UI, as the sidebar lists them and the breadcrumbs
// name them.
import AudioLinesIcon from "@lucide/svelte/icons/audio-lines";
import DiscIcon from "@lucide/svelte/icons/disc-3";
import FileInputIcon from "@lucide/svelte/icons/file-input";
import FingerprintIcon from "@lucide/svelte/icons/fingerprint";
import InfoIcon from "@lucide/svelte/icons/info";
import LinkIcon from "@lucide/svelte/icons/link";
import KeyRoundIcon from "@lucide/svelte/icons/key-round";
import HouseWifiIcon from "@lucide/svelte/icons/house-wifi";
import LibraryIcon from "@lucide/svelte/icons/library";
import ListOrderedIcon from "@lucide/svelte/icons/list-ordered";
import ListMusicIcon from "@lucide/svelte/icons/list-music";
import SettingsIcon from "@lucide/svelte/icons/settings";
import ShieldIcon from "@lucide/svelte/icons/shield";
import ScrollTextIcon from "@lucide/svelte/icons/scroll-text";
import UserIcon from "@lucide/svelte/icons/user";
import UsersIcon from "@lucide/svelte/icons/users";
import { isOn, type FeatureKey, type Features } from "./features";

export type Page =
  | "instance"
  | "queue"
  | "library"
  | "playlists"
  | "sounds"
  | "users"
  | "roles"
  | "activity"
  | "settings"
  | "egresses"
  | "import"
  | "account"
  | "voice"
  | "apps"
  | "pair"
  | "about";

export type PageInfo = {
  page: Page;
  title: string;
  /** The section it belongs to, the first breadcrumb. */
  section: string;
  icon: typeof DiscIcon;
  /** The Host-wide Permission it needs, if any; of several, any one. */
  needs?: string | string[];
  /** Whether needs also counts when held on any one Instance only. */
  orOnAnInstance?: boolean;
  /** Whether only an Owner may open it, whatever their Grants. */
  ownerOnly?: boolean;
  /** The Feature switch it belongs to, if any: while off, no one may open it. */
  feature?: FeatureKey;
  /** Whether it is reached by a link only, not listed in the menus. */
  unlisted?: boolean;
};

export const pages: PageInfo[] = [
  { page: "instance", title: "Instance", section: "Music", icon: DiscIcon },
  { page: "queue", title: "Queue", section: "Music", icon: ListOrderedIcon },
  { page: "library", title: "Library", section: "Music", icon: LibraryIcon, needs: "library.view" },
  { page: "playlists", title: "Playlists", section: "Music", icon: ListMusicIcon, needs: "library.view" },
  {
    page: "sounds",
    title: "Sounds",
    section: "Music",
    icon: AudioLinesIcon,
    needs: ["sounds.play", "sounds.manage"],
    orOnAnInstance: true,
    feature: "soundboard",
  },
  { page: "users", title: "Users", section: "Administration", icon: UsersIcon, needs: "users.manage" },
  { page: "roles", title: "Roles & Grants", section: "Administration", icon: ShieldIcon, needs: "roles.manage" },
  { page: "activity", title: "Activity log", section: "Administration", icon: ScrollTextIcon, needs: "users.manage" },
  { page: "settings", title: "Host settings", section: "Administration", icon: SettingsIcon, needs: "host.settings" },
  { page: "egresses", title: "Egresses", section: "Administration", icon: HouseWifiIcon, needs: "egress.pair", feature: "egress" },
  { page: "import", title: "SinusBot import", section: "Administration", icon: FileInputIcon, ownerOnly: true },
  { page: "account", title: "Account", section: "Profile", icon: UserIcon },
  { page: "voice", title: "Voice identities", section: "Profile", icon: FingerprintIcon },
  {
    page: "apps",
    title: "My apps",
    section: "Profile",
    icon: KeyRoundIcon,
    needs: "companion.authorise",
    feature: "companion-apps",
  },
  {
    page: "pair",
    title: "Pair an app",
    section: "Profile",
    icon: LinkIcon,
    needs: "companion.authorise",
    feature: "companion-apps",
    unlisted: true,
  },
  { page: "about", title: "About", section: "Help", icon: InfoIcon },
];

/** The pages under the User's own menu. */
export const profilePages = pages.filter((p) => p.section === "Profile" && !p.unlisted);

/**
 * Whether someone signed in may open a page, with the Feature switches as
 * features says. onInstances are the Permissions they hold on at least one
 * Instance, which count for pages that say so.
 */
export const mayOpen = (
  p: PageInfo,
  s: { user: { owner: boolean }; permissions: string[] },
  features: Features = {},
  onInstances: string[] = [],
) => {
  const needs = p.needs === undefined ? [] : [p.needs].flat();
  const held = p.orOnAnInstance ? [...s.permissions, ...onInstances] : s.permissions;
  return (
    (!p.feature || isOn(features, p.feature)) &&
    (!p.ownerOnly || s.user.owner) &&
    (needs.length === 0 || needs.some((n) => held.includes(n)))
  );
};

export const pageInfo = (p: Page) => pages.find((x) => x.page === p) ?? pages[0];

