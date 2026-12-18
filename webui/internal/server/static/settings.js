const memoryPanel = document.querySelector("[data-memory-settings]");
if (memoryPanel) {
  const containerOnly = memoryPanel.dataset.memoryMode === "container";
  const gameMemory = document.getElementById("java-memory");
  const maxMemory = document.getElementById("container-memory");
  const maxPlayers = document.getElementById("max-players");
  const status = document.getElementById("memory-status");
  const buttons = Array.from(memoryPanel.querySelectorAll("[data-memory-preset]"));
  const totalMiB = Number(memoryPanel.dataset.systemMemoryMib || 0);
  const minimumReserveMiB = Number(memoryPanel.dataset.minReserveMib || 1024);
  const recommendedReserveMiB = Number(memoryPanel.dataset.recommendedReserveMib || 1536);

  const normalizeMemory = value => {
    const text = String(value || "").trim();
    if (/^[1-9][0-9]*$/.test(text)) return text + "G";
    return /^[1-9][0-9]*[mg]$/i.test(text) ? text.toUpperCase() : text;
  };

  const parseMemoryMiB = (value) => {
    const match = normalizeMemory(value).match(/^([1-9][0-9]*)([mMgG])$/);
    if (!match) return 0;
    const amount = Number(match[1]);
    const mib = match[2].toUpperCase() === "G" ? amount * 1024 : amount;
    return Number.isSafeInteger(mib) ? mib : 0;
  };

  const memoryValue = (mib) => {
    if (mib % 1024 === 0) return `${mib / 1024}G`;
    return `${mib}M`;
  };

  const formatRemaining = (mib) => {
    if (mib >= 1024) return `${(mib / 1024).toFixed(mib % 1024 === 0 ? 0 : 1)} GiB`;
    return `${Math.max(0, Math.round(mib))} MiB`;
  };

  const markPreset = (name) => {
    buttons.forEach((button) => button.classList.toggle("is-selected", button.dataset.memoryPreset === name));
  };

  const reservation = (value) => {
    if (value === "" || value === undefined) return null;
    const mib = Number(value);
    return Number.isSafeInteger(mib) && mib >= 0 ? mib : null;
  };
  const runningMiB = reservation(memoryPanel.dataset.runningMemoryMib);
  const bootMiB = reservation(memoryPanel.dataset.bootMemoryMib);
  const installedMiB = reservation(memoryPanel.dataset.otherMemoryMib);
  const networkMiB = reservation(memoryPanel.dataset.networkMemoryMib);
  const installedStatus = document.getElementById("installed-memory-status");

  const startupOptions = [
    {id: "start-after-setup", prefix: "start-after", reserved: runningMiB},
    {id: "start-on-boot", prefix: "start-boot", reserved: bootMiB},
  ].map(({id, prefix, reserved}) => ({
    reserved,
    toggle: document.getElementById(id),
    preference: document.getElementById(`${prefix}-preference`),
    warning: document.getElementById(`${prefix}-warning`),
    headroom: document.getElementById(`${prefix}-headroom`),
  })).filter(({toggle}) => toggle);

  const revision = memoryPanel.dataset.memoryRevision;
  const saved = typeof history !== "undefined" ? history.state?.setupMemory : null;
  const restored = revision && saved?.revision === revision;
  if (restored) {
    if (gameMemory) gameMemory.value = saved.heap;
    if (maxMemory) maxMemory.value = saved.limit;
    startupOptions.forEach(({toggle, preference}) => { preference.value = saved[toggle.id]; });
  }
  const remember = () => {
    if (!revision || typeof history === "undefined") return;
    const setupMemory = {revision, heap: gameMemory?.value, limit: maxMemory?.value};
    startupOptions.forEach(({toggle, preference}) => { setupMemory[toggle.id] = preference.value; });
    history.replaceState({...history.state, setupMemory}, "");
  };

  const updateStartup = (maximumMiB) => {
    startupOptions.forEach(({reserved, toggle, preference, warning, headroom}) => {
      const known = totalMiB > 0 && reserved !== null;
      const remaining = totalMiB - maximumMiB - (reserved ?? 0);
      const unavailable = !known || totalMiB < 2048 || totalMiB > 16777216 ||
        maximumMiB < 512 || maximumMiB > 1048576 || remaining < minimumReserveMiB;
      toggle.disabled = unavailable;
      toggle.checked = !unavailable && preference.value === "on";
      preference.disabled = !unavailable;
      warning.hidden = !maximumMiB || !unavailable;
      if (!headroom) return;
      const tight = !unavailable && remaining < recommendedReserveMiB;
      headroom.hidden = !maximumMiB || !known;
      headroom.classList.toggle("warning", tight);
      headroom.textContent = jvT(tight ? "ui.40d2cf5cc58b" : "ui.e2fd4a3064c9", {v0: formatRemaining(remaining)});
    });
  };

  const updateStatus = () => {
    if (!status || !maxMemory) return;
    const invalidHeap = !containerOnly && gameMemory && !parseMemoryMiB(gameMemory.value);
    const maximumMiB = invalidHeap ? 0 : parseMemoryMiB(maxMemory.value);
    updateStartup(maximumMiB);
    status.classList.remove("warning", "danger");
    const standaloneRemaining = totalMiB - maximumMiB;
    const installedHeadroom = standaloneRemaining - installedMiB;
    const installedOverCapacity = totalMiB > 0 && maximumMiB > 0 && installedMiB > 0 &&
      (installedHeadroom < minimumReserveMiB ||
        (networkMiB !== null && installedHeadroom - networkMiB < minimumReserveMiB));
    if (installedStatus) {
      installedStatus.hidden = !installedOverCapacity;
      if (installedOverCapacity) {
        installedStatus.textContent = jvT("ui.93dab088e9c4", {v0: formatRemaining(installedMiB)});
      }
    }
    if (!totalMiB) {
      status.textContent = jvT("ui.1ff4a1e67aae");
      status.classList.add("warning");
    } else if (!maximumMiB) {
      status.textContent = invalidHeap ? jvT("ui.fa44f3dc9abc") : jvT("ui.79316905d4b4");
      status.classList.add("warning");
    } else if (standaloneRemaining < minimumReserveMiB) {
      status.textContent = jvT("ui.f48134d2c849", {v0: formatRemaining(standaloneRemaining)});
      status.classList.add("danger");
    } else if (runningMiB === null && startupOptions.length) {
      status.textContent = jvT("ui.ca1844969742");
      status.classList.add("warning");
    } else {
      const remaining = standaloneRemaining - (runningMiB ?? 0);
      if (remaining < minimumReserveMiB) {
        status.textContent = jvT("ui.e2fd4a3064c9", {v0: formatRemaining(remaining)});
        status.classList.add("warning");
      } else if (remaining < recommendedReserveMiB) {
        status.textContent = jvT("ui.40d2cf5cc58b", {v0: formatRemaining(remaining)});
        status.classList.add("warning");
      } else {
        status.textContent = jvT("ui.07b31ffcb6cd", {v0: formatRemaining(remaining)});
      }
    }
  };

  const presetValues = (name) => {
    // Match suggest_memory_values: round the sizing class, not the reserve.
    const totalGiB = totalMiB > 0 ? Math.round(totalMiB / 1024) : 8;

    let baseRecommended, baseMaximum;
    if (totalGiB >= 16) { baseRecommended = 6; baseMaximum = 8; }
    else if (totalGiB >= 8) { baseRecommended = 4; baseMaximum = 6; }
    else if (totalGiB >= 6) { baseRecommended = 3; baseMaximum = 4; }
    else if (totalGiB >= 4) { baseRecommended = 2; baseMaximum = 3; }
    else { baseRecommended = 1; baseMaximum = 2; }

    let heapGiB = baseRecommended;
    if (name === "light") heapGiB = Math.max(2, baseRecommended - 2);
    if (name === "high") heapGiB = Math.min(14, baseRecommended + 2);
    let heapMiB = heapGiB * 1024;
    let maximumMiB = (name === "recommended" ? baseMaximum : heapGiB + (heapGiB >= 4 ? 2 : 1)) * 1024;

    if (totalMiB > 0) {
      const allowedMaximumMiB = Math.floor(totalMiB - Math.max(1024, minimumReserveMiB));
      if (allowedMaximumMiB < 1024) return null;
      // High retains whole-GiB sizing; Recommended and Light can use MiB
      // precision to preserve their heap despite firmware/kernel reservations.
      const limitMiB = name === "high" && allowedMaximumMiB >= 2048
        ? Math.floor(allowedMaximumMiB / 1024) * 1024 : allowedMaximumMiB;
      maximumMiB = Math.min(maximumMiB, limitMiB);
      if (heapMiB > maximumMiB - 512) {
        heapMiB = maximumMiB >= 2048 ? maximumMiB - 1024 : Math.floor(maximumMiB / 2);
      }
    }

    return { heapMiB, maximumMiB };
  };

  const detectPreset = () => {
    const matching = ["recommended", "light", "high"].find((name) => {
      const values = presetValues(name);
      return values && (containerOnly || parseMemoryMiB(gameMemory?.value) === values.heapMiB) &&
        parseMemoryMiB(maxMemory?.value) === values.maximumMiB;
    });
    markPreset(matching || "custom");
  };

  const applyPreset = (name) => {
    if (name === "custom") {
      markPreset("custom");
      if (containerOnly) maxMemory?.focus();
      else if (gameMemory) gameMemory.focus();
      updateStatus();
      return;
    }
    if ((!containerOnly && !gameMemory) || !maxMemory) return;
    const values = presetValues(name);
    if (!values) return;
    if (!containerOnly) gameMemory.value = memoryValue(values.heapMiB);
    maxMemory.value = memoryValue(values.maximumMiB);
    markPreset(name);
    updateStatus();
    remember();
  };

  buttons.forEach((button) => {
    button.addEventListener("click", () => applyPreset(button.dataset.memoryPreset));
  });

  [gameMemory, maxMemory].forEach((input) => {
    if (!input) return;
    const memoryChanged = () => {
      detectPreset();
      updateStatus();
      remember();
    };
    input.addEventListener("input", memoryChanged);
    input.addEventListener("change", () => {
      input.value = normalizeMemory(input.value);
      memoryChanged();
    });
  });

  startupOptions.forEach(({toggle, preference}) => {
    toggle.addEventListener("change", () => {
      preference.value = toggle.checked ? "on" : "off";
      remember();
    });
  });

  if (maxPlayers) {
    maxPlayers.addEventListener("change", () => {
      detectPreset();
      updateStatus();
    });
  }

  detectPreset();
  updateStatus();
}

const versionPolicy = document.getElementById("version-policy");
const versionInput = document.getElementById("minecraft-version");
const specificVersionField = document.getElementById("specific-version-field");
if (versionPolicy && versionInput && specificVersionField) {
  const form = versionPolicy.closest("form");
  const preview = document.getElementById("setup-version-preview");
  const next = form?.querySelector('button[name="direction"][value="next"]');
  let sequence = 0;
  let timer;
  const channelLabel = (channel) => ({ PRODUCTION: jvT("leaf.production"), TESTING: jvT("leaf.testing"), UNSUPPORTED: jvT("ui.54324658e2eb"), STABLE: jvT("ui.90ee305714d7"), BETA: jvT("ui.703390318bd5"), ALPHA: jvT("ui.b1a96dd646bc"), RELEASE: jvT("ui.e020e3c67bd0") })[channel] || channel || jvT("ui.ca1844969742");
  const show = (status, policy, pending = false) => {
    const make = (tag, className, value) => {
      const node = document.createElement(tag);
      node.className = className;
      node.textContent = value;
      return node;
    };
    const toggle = form.querySelector("[data-bedrock-toggle]");
    const software = form.dataset?.serverType;
    let reason = status.reason;
    if (software === "leaf") {
      const selected = versionInput.value || versionInput.dataset?.version || "";
      versionInput.replaceChildren(new Option("", ""), ...(status.leaf_versions || []).map(
        item => new Option(item.game + " - " + channelLabel(item.channel), item.game)));
      versionInput.value = selected;
      delete versionInput.dataset.version;
      if (!status.selected_candidate && policy === "recommended") reason = jvT("leaf.no_production");
      if (["TESTING", "UNSUPPORTED"].includes(status.candidate_channel)) reason = channelLabel(status.candidate_channel);
    }
    const managed = status.managed_crossplay_available === true;
    const crossplayEnabled = managed && status.crossplay_enabled === true;
    if (toggle && !pending) {
      toggle.disabled = !managed || (!status.selected_candidate && !crossplayEnabled);
      toggle.checked = crossplayEnabled;
    }
    const summary = make("div", "notice " + (status.selected_candidate ? "success" : "warning") + " setup-version-panel", "");
    summary.append(make("span", "setup-version-kicker", policy === "recommended" ? jvT("ui.d70604e84304") : policy === "latest" ? jvT("ui.8730d3c2022a") : jvT("ui.0b85c4d8a4ba")));
    if (status.selected_candidate) {
      summary.append(make("strong", "setup-version-candidate", status.selected_candidate));
      summary.append(make("span", "setup-version-note", jvT("ui.f8105739960e", {v0: (channelLabel(status.candidate_channel))})));
    } else {
      summary.append(make("p", "setup-version-explanation", reason || jvT("ui.6cd62188f456")));
    }
    preview.replaceChildren(summary);
    if (pending) {
      preview.append(make("p", "setup-version-compatibility", jvT("ui.97a94e9a52fc")));
      return;
    }
    if (status.selected_candidate && reason && (!crossplayEnabled || status.crossplay_compatible || (software === "leaf" && ["TESTING", "UNSUPPORTED"].includes(status.candidate_channel)))) {
      preview.append(make("div", "notice warning setup-version-panel setup-version-explanation", reason));
    }
    const compatibility = make("div", "notice " + (!crossplayEnabled || status.crossplay_compatible ? "success" : "warning") + " setup-version-compatibility", "");
    const selected = status.selected_candidate;
    const supported = status.crossplay_supported_version;
    if (!managed) {
      compatibility.append(make("p", "", jvT("ui.869dd17f477a")));
    } else if (crossplayEnabled && status.crossplay_compatible) {
      compatibility.append(make("p", "", jvT("ui.a4582db875ce", {v0: (selected)})));
    } else if (crossplayEnabled) {
      compatibility.append(make("p", "", jvT("ui.b3f2d3d83df9")));
      if (supported) compatibility.append(make("p", "", jvT("setup.crossplay_supported_version", {v0: (supported)})));
    } else if (selected) {
      compatibility.append(make("p", "", jvT("ui.8e590792a1f3").trim()));
    } else {
      compatibility.append(make("p", "", jvT("ui.921968d62cc1")));
    }
    preview.append(compatibility);
    next.disabled = !status.selected_candidate || (crossplayEnabled && !status.crossplay_compatible);
  };
  const showNotice = (message, severity = "") => {
    const panel = document.createElement("div");
    panel.className = "notice " + severity + " setup-version-panel";
    const title = document.createElement("span");
    title.className = "setup-version-kicker";
    title.textContent = versionPolicy.value === "recommended" ? jvT("ui.d70604e84304") : versionPolicy.value === "latest" ? jvT("ui.8730d3c2022a") : jvT("ui.0b85c4d8a4ba");
    const explanation = document.createElement("p");
    explanation.className = "setup-version-explanation";
    explanation.textContent = message;
    panel.append(title, explanation);
    preview.replaceChildren(panel);
  };
  let active;
  const refresh = async () => {
    clearTimeout(timer);
    const policy = versionPolicy.value;
    const version = policy === "pinned" ? (versionInput.value || versionInput.dataset?.version || "").trim() : "";
    const enabled = !!form.querySelector("[data-bedrock-toggle]")?.checked;
    const key = JSON.stringify([policy, version, enabled]);
    if (active?.key === key) return;
    active?.controller.abort();
    active = null;
    const ticket = ++sequence;
    next.disabled = true;
    showNotice(jvT("ui.c193a42f50aa"));
    if (policy === "pinned" && !version && form.dataset.serverType !== "leaf") { showNotice(jvT("ui.77012c65b90d"), "warning"); return; }
    const controller = new AbortController();
    active = { key, controller };
    const request = async bedrock => {
      const query = new URLSearchParams({ policy, version, bedrock_enabled: bedrock ? "on" : "off" });
      const response = await fetch((form?.dataset.versionPreviewUrl || "/setup/version-preview") + "?" + query,
        { credentials: "same-origin", cache: "no-store", signal: controller.signal });
      if (!response.ok) throw new Error();
      const status = await response.json();
      return status;
    };
    try {
      if (enabled && ["fabric", "neoforge"].includes(form.dataset.serverType)) {
        const discovery = await request(false);
        if (ticket !== sequence) return;
        show(discovery, policy, true);
      }
      const status = await request(enabled);
      if (ticket === sequence) show(status, policy);
    } catch (_) { if (ticket === sequence) showNotice(jvT("ui.6b1be7716cd4"), "error"); }
    finally { if (ticket === sequence) active = null; }
  };
  const updateVersionHelp = () => {
    const specific = versionPolicy.value === "pinned";
    specificVersionField.hidden = !specific;
    versionInput.required = specific;
    versionInput.readOnly = !specific;
    if (!specific) versionInput.value = "";
    refresh();
  };
  form?.querySelector("[data-bedrock-toggle]")?.addEventListener("change", refresh);
  versionPolicy.addEventListener("change", updateVersionHelp);
  versionInput.addEventListener("input", () => { clearTimeout(timer); active?.controller.abort(); active = null; ++sequence; next.disabled = true; showNotice(jvT("ui.c193a42f50aa")); timer = setTimeout(refresh, 300); });
  form?.addEventListener("submit", (event) => { if (event.submitter?.value === "next" && next.disabled) event.preventDefault(); });
  updateVersionHelp();
}

if (window.location.hash === "#review") {
  const review = document.getElementById("review");
  if (review) review.scrollIntoView({ block: "start" });
}


const imageChannel = document.getElementById("image-channel");
const imageTag = document.getElementById("image-tag");
const customImageTagField = document.getElementById("custom-image-tag-field");
const customImageTag = document.getElementById("custom-image-tag");
if (imageChannel && imageTag && customImageTagField && customImageTag) {
  const syncImageChannel = () => {
    const custom = imageChannel.value === "custom";
    customImageTagField.hidden = !custom;
    if (custom) {
      imageTag.value = customImageTag.value.trim();
      customImageTag.required = true;
    } else {
      imageTag.value = imageChannel.value;
      customImageTag.required = false;
    }
  };
  imageChannel.addEventListener("change", () => {
    syncImageChannel();
    if (imageChannel.value === "custom") customImageTag.focus();
  });
  customImageTag.addEventListener("input", syncImageChannel);
  syncImageChannel();
}



const setupConnections = document.querySelector("[data-setup-connections]");
if (setupConnections) {
  const bedrockToggle = setupConnections.querySelector("[data-bedrock-toggle]");
  const bedrockPortField = setupConnections.querySelector("[data-bedrock-port-field]");
  const syncBedrockPort = () => {
    if (bedrockPortField) {
      const enabled = !!bedrockToggle?.checked;
      bedrockPortField.classList.toggle("is-disabled", !enabled);
      // Preserve submission of the existing port while cross-play is off.
      const port = bedrockPortField.querySelector("input");
      if (port) { port.readOnly = !enabled; port.setAttribute("aria-disabled", String(!enabled)); }
    }
  };
  bedrockToggle?.addEventListener("change", syncBedrockPort);
  syncBedrockPort();
}

// These buttons reflect form selection only; the server owns every state transition.
for (const form of document.querySelectorAll("[data-simple-setup]")) {
  const next = form.querySelector("[data-simple-next]");
  if (next) form.addEventListener("change", () => { next.disabled = !form.querySelector('input[type="radio"]:checked:not(:disabled)'); });
}
