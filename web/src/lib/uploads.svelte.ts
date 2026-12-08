// The upload queue: files and directories dropped on, or browsed into, the
// Library. Each file goes in its own request, 3 at a time, so one bad file
// doesn't stop the rest; dropped directories become folders, merging into
// folders of the same name. It outlives the Library page, so uploads keep
// going, and stay listed, while the User looks elsewhere.
import { ApiError, createFolder, uploadTrack, type Uploaded } from "./api";

/** Where a file is in the queue, and how it ended. */
export type UploadState =
  | "waiting"
  | "uploading"
  | "done"
  | "duplicate"
  | "notAudio"
  | "failed"
  | "cancelled";

/** One file, or a directory that couldn't become a folder. */
export type Upload = {
  id: number;
  /** Its path within what was dropped, such as "Rock/Song.mp3". */
  name: string;
  file: File | null;
  /** The folder it goes into, null for the top of the Library, and its name. */
  folderId: number | null;
  folderName: string;
  state: UploadState;
  /** The fraction sent, while uploading. */
  progress: number;
  /** The Track it added or, for a duplicate, the one already there. */
  track: Uploaded | null;
  /** What went wrong, once failed. */
  error: string;
};

/** Where dropped or browsed files go. */
export type UploadTarget = {
  folderId: number | null;
  /** Its name, "the Library" for the top. */
  folderName: string;
  /** Whether the User may create folders, which dropped directories need. */
  mayCreateFolders: boolean;
};

/** How many files upload at a time. */
const parallel = 3;

// Files that are surely not audio aren't sent at all: cover art and notes
// in a dropped directory, and hidden files such as .DS_Store. Anything
// else is left to the Host, which answers 415 for a file without audio.
const surelyNotAudio = (f: File) => /^(image|text)\//.test(f.type) || f.name.startsWith(".");

export class Uploads {
  items = $state<Upload[]>([]);
  /** Counts the Tracks and folders added, so the Library can refetch. */
  changes = $state(0);
  #nextId = 0;
  #running = 0;
  /** Bumped by cancelWaiting, so that directory walks stop adding files. */
  #generation = 0;

  /** How many files are waiting or uploading. */
  readonly pending = $derived(this.items.filter((u) => u.state === "waiting" || u.state === "uploading").length);

  /** Queues files chosen with Browse. */
  addFiles(files: Iterable<File>, to: UploadTarget) {
    for (const f of files) this.#queue(f, f.name, to.folderId, to.folderName);
    this.#pump();
  }

  /**
   * Queues what was dropped: files, and directories with everything in them.
   * Take the entries from the DataTransfer during the drop event, as it
   * empties afterwards.
   */
  async addEntries(entries: FileSystemEntry[], to: UploadTarget) {
    const generation = this.#generation;
    for (const e of entries) await this.#walk(e, "", to.folderId, to.folderName, to, generation);
  }

  /** Cancels one file that hasn't started. */
  cancel(id: number) {
    const u = this.items.find((u) => u.id === id);
    if (u?.state === "waiting") u.state = "cancelled";
  }

  /** Cancels every file that hasn't started, and stops directory walks. */
  cancelWaiting() {
    this.#generation++;
    for (const u of this.items) if (u.state === "waiting") u.state = "cancelled";
  }

  /** Drops finished files from the list. */
  clearFinished() {
    this.items = this.items.filter((u) => u.state === "waiting" || u.state === "uploading");
  }

  async #walk(
    entry: FileSystemEntry,
    prefix: string,
    folderId: number | null,
    folderName: string,
    to: UploadTarget,
    generation: number,
  ) {
    if (generation !== this.#generation) return;
    const name = prefix + entry.name;
    if (isFile(entry)) {
      try {
        this.#queue(await new Promise<File>((ok, fail) => entry.file(ok, fail)), name, folderId, folderName);
        this.#pump();
      } catch (e) {
        this.#failed(name, folderId, folderName, message(e));
      }
      return;
    }
    if (!isDirectory(entry)) return;
    if (!to.mayCreateFolders) {
      this.#failed(`${name}/`, folderId, folderName, "Uploading a directory needs the Permission to organise folders.");
      return;
    }
    let id: number;
    try {
      id = (await createFolder(entry.name, folderId, true)).id;
      this.changes++;
    } catch (e) {
      this.#failed(`${name}/`, folderId, folderName, message(e));
      return;
    }
    try {
      const reader = entry.createReader();
      // readEntries answers in batches until it answers none.
      for (;;) {
        const batch = await new Promise<FileSystemEntry[]>((ok, fail) => reader.readEntries(ok, fail));
        if (batch.length === 0) break;
        for (const e of batch) await this.#walk(e, `${name}/`, id, entry.name, to, generation);
      }
    } catch (e) {
      this.#failed(`${name}/`, folderId, folderName, message(e));
    }
  }

  #queue(file: File, name: string, folderId: number | null, folderName: string) {
    const skip = surelyNotAudio(file);
    this.items.push({
      id: this.#nextId++,
      name,
      file,
      folderId,
      folderName,
      state: skip ? "notAudio" : "waiting",
      progress: 0,
      track: null,
      error: "",
    });
  }

  #failed(name: string, folderId: number | null, folderName: string, error: string) {
    this.items.push({
      id: this.#nextId++,
      name,
      file: null,
      folderId,
      folderName,
      state: "failed",
      progress: 0,
      track: null,
      error,
    });
  }

  /** Starts waiting files while fewer than parallel upload. */
  #pump() {
    while (this.#running < parallel) {
      const u = this.items.find((u) => u.state === "waiting");
      if (!u) return;
      u.state = "uploading";
      this.#running++;
      void this.#send(u).finally(() => {
        this.#running--;
        this.#pump();
      });
    }
  }

  async #send(u: Upload) {
    // A waiting Upload always has its file.
    if (!u.file) return;
    try {
      const track = await uploadTrack(u.file, u.folderId, (sent) => (u.progress = sent));
      u.track = track;
      u.state = track.duplicate ? "duplicate" : "done";
      if (!track.duplicate) this.changes++;
    } catch (e) {
      if (e instanceof ApiError && e.status === 415) {
        u.state = "notAudio";
      } else {
        u.state = "failed";
        u.error = message(e);
      }
    }
    // The file isn't needed any more; don't keep it in memory.
    u.file = null;
  }
}

const isFile = (e: FileSystemEntry): e is FileSystemFileEntry => e.isFile;
const isDirectory = (e: FileSystemEntry): e is FileSystemDirectoryEntry => e.isDirectory;
const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

/** The one upload queue. */
export const uploads = new Uploads();
