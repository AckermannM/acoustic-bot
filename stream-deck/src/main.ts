// The plugin's entry point (bin/plugin.js in the .sdPlugin folder): the app
// starts it with Node.js 20 or later.
import { realClock } from "./clock";
import { connect, elgatoStreamDeck } from "./elgato";
import { startPlugin } from "./plugin";

// startPlugin registers the actions at once and then waits for the global
// settings, which the SDK sends once connected.
const started = startPlugin(elgatoStreamDeck, { clock: realClock });
await connect();
await started;
