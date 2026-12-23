import App from "./App.svelte";
import { captureAdminSecret } from "./lib/admin";

captureAdminSecret();

const app = new App({
  target: document.getElementById("app")!,
});

export default app;
