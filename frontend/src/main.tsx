// Client-only Qwik app: the event loader is normally inlined by SSR, so load it here.
import "@builder.io/qwik/qwikloader.js";
import { render } from "@builder.io/qwik";
import { App } from "./app";
import "./global.css";

render(document.getElementById("app")!, <App />);
