// One embedded catalog contract for server-rendered and authored browser messages.
(() => {
  'use strict';
  const language = globalThis.justVoxelLanguage;
  Object.freeze(language.messages);
  Object.freeze(language.source);
  const sourceKeys = new Map(Object.entries(language.source).map(([key, value]) => [value, key]));
  const canonicalMessages = new Map(Object.entries(language.messages).map(([key, value]) => [value, language.source[key]]));
  Object.defineProperty(globalThis, "jvC", {value: value => canonicalMessages.get(value) ?? value});
  Object.defineProperty(globalThis, "jvS", {value: value => sourceKeys.has(value) ? jvT(sourceKeys.get(value)) : value});
  Object.defineProperty(globalThis, 'jvT', {value: (key, values = {}) => {
    const message = language.messages[key] ?? key;
    return message.replace(/\{([A-Za-z][A-Za-z0-9_]*)\}/g, (token, name) =>
      Object.prototype.hasOwnProperty.call(values, name) ? String(values[name]) : token);
  }});
  Object.defineProperty(globalThis, "jvResetDiagnostic", {value: (value = "") => {
    const identity = value.match(/ \((jv-[a-z0-9]{6,12}|[0-9a-f-]{36})\)$/);
    const source = identity ? value.slice(0, identity.index) : value;
    const key = sourceKeys.get(source);
    if (!key?.startsWith("reset.verification.")) return value;
    return identity ? jvT("reset.verification.identity", {message: jvT(key), id: identity[1]}) : jvT(key);
  }});
  Object.defineProperty(globalThis, "jvNotify", {value: (row, kind = "", message = "") => {
    if (!row) return;
    row.classList?.add("workspace-notification");
    if (row.dataset) {
      if (kind && message) row.dataset.notification = kind;
      else delete row.dataset.notification;
    }
    row.textContent = kind ? jvS(message) : message;
  }});
  // Escape catalog text before inserting existing escaped HTML placeholders.
  Object.defineProperty(globalThis, 'jvH', {value: (key, values = {}) => {
    const text = (language.messages[key] ?? language.source[key] ?? key)
      .replace(/[&<>"']/g, char => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[char]));
    return text.replace(/\{([A-Za-z][A-Za-z0-9_]*)\}/g, (token, name) =>
      Object.prototype.hasOwnProperty.call(values, name) ? String(values[name]) : token);
  }});
  // Every modal names its real dismissal action. Enter and submit controls
  // never participate, including when a mandatory gate has no enabled exit.
  const wiredPopups = new WeakMap();
  let openPopups = [];
  const activePopup = () => {
    openPopups = openPopups.filter(popup => popup.isConnected && popup.matches(":modal"));
    return openPopups.at(-1);
  };
  Object.defineProperty(globalThis, "jvOpenPopup", {value: dialog => {
    if (!dialog || dialog.open) return;
    if (!wiredPopups.has(dialog)) {
      let outsidePointer = null;
      let outsideRelease = false;
      const outside = event => {
        if (event.target !== dialog) return false;
        const rect = dialog.getBoundingClientRect();
        return event.clientX < rect.left || event.clientX >= rect.right ||
          event.clientY < rect.top || event.clientY >= rect.bottom;
      };
      const dismiss = () => {
        if (dialog !== activePopup()) return;
        const action = [...dialog.querySelectorAll("button[type=button][data-popup-dismiss], a[data-popup-dismiss]")]
          .find(button => !button.disabled && button.getClientRects().length);
        action?.click();
      };
      dialog.addEventListener("cancel", event => {
        if (event.target !== dialog) return;
        event.preventDefault();
        dismiss();
      });
      dialog.addEventListener("pointerdown", event => {
        outsideRelease = false;
        outsidePointer = event.isPrimary && event.button === 0 && outside(event) ? event.pointerId : null;
      });
      dialog.addEventListener("pointerup", event => {
        outsideRelease = outsidePointer === event.pointerId && outside(event);
        outsidePointer = null;
      });
      dialog.addEventListener("pointercancel", () => { outsidePointer = null; outsideRelease = false; });
      dialog.addEventListener("click", event => {
        const backdropClick = outsideRelease && outside(event);
        outsideRelease = false;
        if (backdropClick) dismiss();
      });
      wiredPopups.set(dialog, () => { outsidePointer = null; outsideRelease = false; });
    }
    wiredPopups.get(dialog)();
    dialog.showModal();
    openPopups = openPopups.filter(popup => popup !== dialog && popup.isConnected && popup.matches(":modal"));
    openPopups.push(dialog);
  }});

  Object.defineProperty(globalThis, "jvPopupHeader", {value: (category, title) => {
    const heading = document.createElement("div");
    heading.className = "jv-popup-heading";
    const label = document.createElement("p");
    label.className = "eyebrow";
    label.textContent = category;
    heading.append(label, title);
    return heading;
  }});

  Object.defineProperty(globalThis, "jvPopupFrame", {value: (card, heading, actions, ...content) => {
    card.classList.add("jv-popup-card");
    const body = document.createElement("div");
    body.className = "jv-popup-body";
    body.append(...content);
    actions.classList.add("jv-popup-actions");
    card.replaceChildren(heading, body, actions);
    return body;
  }});

  Object.defineProperty(globalThis, "jvConfirmPopup", {value: (category, titleText, message, confirmText) => new Promise(resolve => {
    const dialog = document.createElement("dialog");
    dialog.className = "jv-popup";
    dialog.setAttribute("aria-label", titleText);
    const card = document.createElement("div");
    const title = document.createElement("h2");
    title.textContent = titleText;
    const copy = document.createElement("p");
    copy.textContent = message;
    const actions = document.createElement("div");
    const cancel = document.createElement("button");
    cancel.type = "button";
    cancel.className = "secondary";
    cancel.textContent = jvT("ui.19766ed6ccb2");
    cancel.dataset.popupDismiss = "";
    cancel.addEventListener("click", () => dialog.close());
    const confirm = document.createElement("button");
    confirm.type = "button";
    confirm.className = "danger";
    confirm.textContent = confirmText;
    let accepted = false;
    confirm.addEventListener("click", () => {
      accepted = true;
      dialog.close();
    });
    actions.append(cancel, confirm);
    jvPopupFrame(card, jvPopupHeader(category, title), actions, copy);
    dialog.append(card);
    document.body.append(dialog);
    dialog.addEventListener("close", () => { dialog.remove(); resolve(accepted); }, {once: true});
    jvOpenPopup(dialog);
  })});

  document.addEventListener('click', event => {
    if (event.target.closest('[data-language-open]')) {
      const dialog = document.querySelector('[data-language-dialog]');
      if (!dialog) return;
      // Capture local query state as it is now, including workspace navigation.
      dialog.querySelector('[name="return"]').value = location.pathname + location.search;
      jvOpenPopup(dialog);
    }
    if (event.target.closest('[data-language-close]')) event.target.closest('dialog').close();
  });
})();
