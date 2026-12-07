import PocketBase from "../../vendor/pocketbase.es.mjs";
import { Connection } from "./ui.js";

export function client() {
  const pb = new PocketBase(window.location.origin);
  pb.autoCancellation(false);
  return pb;
}

export async function getJSON(url) {
  const response = await fetch(url, { headers: { Accept: "application/json" }, credentials: "same-origin" });
  let body = null;
  try {
    body = await response.json();
  } catch (e) {}
  if (!response.ok) {
    const error = new Error((body && body.message) || `HTTP ${response.status}`);
    error.status = response.status;
    error.body = body;
    throw error;
  }
  return body;
}

export class LiveView {
  constructor({ pb, load, subscribe, onError }) {
    this.pb = pb;
    this.load = load;
    this.subscribe = subscribe;
    this.onError = onError;
    this.conn = new Connection();
    this.connectedOnce = false;
    this.retryTimer = null;
  }

  async start() {
    await this.refresh();
    this.pb.realtime.onDisconnect = () => this.down();
    try {
      await this.pb.realtime.subscribe("PB_CONNECT", () => this.connected());
      await this.subscribe();
    } catch (error) {
      this.down();
    }
    window.addEventListener("online", () => this.refresh());
    window.addEventListener("offline", () => this.down());
  }

  async refresh() {
    try {
      await this.load();
      if (this.conn.state === "down") this.conn.set(this.pb.realtime.isConnected ? "live" : "down");
      return true;
    } catch (error) {
      this.down();
      if (this.onError) this.onError(error);
      clearTimeout(this.retryTimer);
      this.retryTimer = setTimeout(() => this.refresh(), 5000);
      return false;
    }
  }

  connected() {
    this.conn.set("live");
    if (this.connectedOnce) this.refresh();
    this.connectedOnce = true;
  }

  down() {
    this.conn.set("down");
  }
}
