import { html, LitElement } from "lit";
import { customElement, property } from "lit/decorators.js";
import { SignalController } from "@/lib/signal-controller";
import { activeConversation, conversationList } from "./store";
import { chatApi } from "./api";
import { loadIfCurrent } from "@/lib/async";
import "@/layouts/app-layout.ts";
import "./components/chat-layout.ts";
import "./components/create-dm-dialog.ts";
import { localized } from "@lit/localize";

const IC_STYLES = `
plume-inbox-chat-page {
  display: block;
  height: 100svh;
  overflow: hidden;
}
`;

/**
 * Light DOM: required for @atlaskit/pragmatic-drag-and-drop in the chat
 * sidebar. Styles are global, prefixed `ic-`.
 */
@localized()
@customElement("plume-inbox-chat-page")
export class PlumeInboxChatPage extends LitElement {
  createRenderRoot() {
    return this;
  }

  @property()
  conversationId = "";

  #signals = new SignalController(this);
  #syncedId = "";

  connectedCallback(): void {
    super.connectedCallback();
    this.#signals.watch(conversationList);
  }

  protected willUpdate(changed: Map<string, unknown>) {
    if (changed.has("conversationId")) {
      this.#syncUrlToSignal();
    }
  }

  async #syncUrlToSignal() {
    const id = this.conversationId;

    if (!id) {
      activeConversation.value = null;
      this.#syncedId = "";
      return;
    }

    if (id === this.#syncedId) return;

    const found = conversationList.value.find((c) => c.id === id);
    if (found) {
      activeConversation.value = found;
      this.#syncedId = id;
      return;
    }

    await loadIfCurrent(
      id,
      () => (this.isConnected ? this.conversationId : ""),
      () => chatApi.getConversation(id),
      (conv) => {
        activeConversation.value = conv;
        this.#syncedId = id;
      },
      () => {
        activeConversation.value = null;
        this.#syncedId = "";
      },
    );
  }

  protected render() {
    return html`
      <style>
        ${IC_STYLES}
      </style>
      <plume-app-layout data-fullscreen>
        <plume-chat-layout
          mode="dms"
          conversationId="${this.conversationId}"
        ></plume-chat-layout>
        <plume-create-dm-dialog></plume-create-dm-dialog>
      </plume-app-layout>
    `;
  }
}

declare global {
  interface HTMLElementTagNameMap {
    "plume-inbox-chat-page": PlumeInboxChatPage;
  }
}
