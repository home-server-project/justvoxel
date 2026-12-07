(() => {
  function initNewBackups(root = document) {
    if (!root) return;
    if (root.dataset?.newBackupsInitialized === "true") return;
    if (root.dataset) root.dataset.newBackupsInitialized = "true";

    const checkboxes = [...root.querySelectorAll("[data-backup-select]")];
    const serverFilter = root.querySelector("[data-backup-server-filter]");
    const backupCards = [...root.querySelectorAll("[data-backup-card]")];
    const visibleCount = root.querySelector("[data-backup-visible-count]");
    const visibleSize = root.querySelector("[data-backup-visible-size]");
    const filterEmpty = root.querySelector("[data-backup-filter-empty]");
    const selectedCount = root.querySelector("[data-backup-selected-count]");
    const deleteButton = root.querySelector("[data-backup-delete-selected]");
    const restoreButton = root.querySelector("[data-backup-restore-selected]");
    const restoreBusy = restoreButton?.dataset.restoreBusy === "1";
    const csrf = root.querySelector("[data-backup-delete-csrf]")?.value || "";
    const pageError = root.querySelector("[data-backup-delete-page-error]");

    const dialog = root.querySelector("[data-backup-delete-dialog]");
    const cancelButton = dialog?.querySelector("[data-backup-delete-cancel]");
    const applyButton = dialog?.querySelector("[data-backup-delete-apply]");
    const summary = dialog?.querySelector("[data-backup-delete-summary]");
    const reviewList = dialog?.querySelector("[data-backup-delete-review-list]");
    const warnings = dialog?.querySelector("[data-backup-delete-warnings]");
    const confirmationControl = dialog?.querySelector("[data-backup-delete-confirmation-control]");
    const confirmation = dialog?.querySelector("[data-backup-delete-confirmation]");
    const confirmationSlider = dialog?.querySelector("[data-destructive-slider]");
    const confirmationToggle = dialog?.querySelector("[data-destructive-toggle]");
    const dialogError = dialog?.querySelector("[data-backup-delete-dialog-error]");

    let reviewedPlan = null;
    let reviewedIDs = [];
    let deleteApplying = false;
    let filterGeneration = 0;
    let activeServerFilter = "all";

    // Folder-based backup references are local UI grouping only.
    // Both current and retired server folders appear when they contain backups.
    const serverIDs = new Set();
    backupCards.forEach((card) => {
      const id = card.querySelector("[data-backup-select]")?.value || "";
      const match = /^(jv-[a-z0-9]{6,12})\/[^/]+$/.exec(id);
      card.dataset.backupServer = match ? match[1] : "legacy";
      if (match) serverIDs.add(match[1]);
    });
    if (serverFilter) {
      const legacyOption = serverFilter.querySelector('option[value="legacy"]');
      [...serverIDs].sort().forEach((id) => {
        const option = document.createElement("option");
        option.value = id;
        option.textContent = jvT("ui.194890a33f97") + id;
        serverFilter.insertBefore(option, legacyOption);
      });
    }

    function selectedBoxes() {
      return checkboxes.filter((box) => box.checked && !box.closest("[data-backup-card]")?.hidden);
    }
    function selectedIDs() {
      return selectedBoxes().map((box) => box.dataset.backupDeleteRef || box.value);
    }

    function updateSelection() {
      const count = selectedIDs().length;
      if (selectedCount) selectedCount.textContent = String(count);
      if (deleteButton) deleteButton.disabled = count === 0;
      if (restoreButton) restoreButton.disabled = count !== 1 || restoreBusy;
    }

    checkboxes.forEach((box) => box.addEventListener("change", updateSelection));

    function updateServerFilter() {
      if (!serverFilter) return;
      if (deleteApplying) {
        serverFilter.value = activeServerFilter;
        return;
      }
      activeServerFilter = serverFilter.value;
      filterGeneration += 1;
      closeDialog();
      closeRestoreDialog();

      let count = 0;
      let bytes = 0;
      backupCards.forEach((card) => {
        const show = activeServerFilter === "all" || card.dataset.backupServer === activeServerFilter;
        card.hidden = !show;
        const box = card.querySelector("[data-backup-select]");
        if (box) box.checked = false;
        if (show) {
          count += 1;
          bytes += Number(card.dataset.backupSizeBytes || 0);
        }
      });
      if (visibleCount) visibleCount.textContent = String(count);
      if (visibleSize) visibleSize.textContent = formatBytes(bytes);
      if (filterEmpty) filterEmpty.hidden = count !== 0;
      updateSelection();
    }

    serverFilter?.addEventListener("change", updateServerFilter);
    updateSelection();

    const restoreDialog = root.querySelector("[data-backup-restore-dialog]");
    const restoreCancel = restoreDialog?.querySelector("[data-backup-restore-cancel]");
    const restoreID = restoreDialog?.querySelector("[data-backup-restore-id]");
    const restoreName = restoreDialog?.querySelector("[data-backup-restore-name]");

    function closeRestoreDialog() {
      restoreDialog?.close();
    }

    restoreButton?.addEventListener("click", () => {
      const ids = selectedIDs();
      if (ids.length !== 1 || !restoreDialog || restoreBusy) return;
      const archive = selectedBoxes()[0].dataset.backupRestoreId || selectedBoxes()[0].value;
      if (restoreID) restoreID.value = archive;
      if (restoreName) restoreName.textContent = archive;
      jvOpenPopup(restoreDialog);
    });
    restoreCancel?.addEventListener("click", closeRestoreDialog);

    function showNotification(node, kind, message) {
      if (!node) return;
      jvNotify(node, kind, message);
      node.hidden = false;
    }

    function clearError(node) {
      if (!node) return;
      jvNotify(node);
      node.hidden = true;
    }

    function formatBytes(bytes) {
      const value = Number(bytes || 0);
      if (!Number.isFinite(value) || value <= 0) return "0 B";
      const units = ["B", "KiB", "MiB", "GiB", "TiB"];
      let amount = value;
      let unit = 0;
      while (amount >= 1024 && unit < units.length - 1) {
        amount /= 1024;
        unit += 1;
      }
      return (unit === 0 ? amount.toFixed(0) : amount.toFixed(1)) + " " + units[unit];
    }

    async function postDelete(path, ids, extra = {}) {
      const body = new URLSearchParams();
      body.set("csrf", csrf);
      ids.forEach((id) => body.append("backup_id", id));
      Object.entries(extra).forEach(([key, value]) => body.set(key, value || ""));

      const response = await fetch(path, {
        method: "POST",
        headers: { "Content-Type": "application/x-www-form-urlencoded" },
        body: body.toString(),
        credentials: "same-origin",
      });
      let payload = null;
      try {
        payload = await response.json();
      } catch (_) {
        payload = null;
      }
      if (!response.ok || !payload?.ok) {
        throw new Error(payload?.error || jvT("ui.656efab9d38a"));
      }
      return payload;
    }

    function renderPlan(payload) {
      reviewedPlan = payload.proposed;
      if (summary) {
        const noun = reviewedPlan.count === 1 ? "backup" : "backups";
        summary.textContent = jvT("ui.85941fb9c992") + reviewedPlan.count + " " + noun + " using " + formatBytes(reviewedPlan.total_size_bytes) + "?";
      }
      if (reviewList) {
        reviewList.replaceChildren();
        reviewedPlan.backups.forEach((backup) => {
          const row = document.createElement("div");
          row.className = "backup-delete-review-item";
          const name = document.createElement("code");
          name.textContent = backup.id.split("/").pop();
          const size = document.createElement("span");
          size.textContent = formatBytes(backup.size_bytes);
          row.append(name, size);
          reviewList.appendChild(row);
        });
      }
      if (warnings) {
        warnings.replaceChildren();
        (payload.warnings || []).forEach((message) => {
          const notice = document.createElement("div");
          notice.className = "notice warning";
          notice.textContent = message;
          warnings.appendChild(notice);
        });
      }
      if (confirmationControl) confirmationControl.dataset.confirmValue = reviewedPlan.confirmation || "";
      if (confirmation) confirmation.value = "";
      if (confirmationSlider) confirmationSlider.value = "0";
      if (confirmationToggle) confirmationToggle.checked = false;
      confirmationControl?._justVoxelDestructiveSync?.();
      clearError(dialogError);
    }

    deleteButton?.addEventListener("click", async () => {
      const ids = selectedIDs();
      if (ids.length === 0 || !dialog) return;
      const generation = filterGeneration;

      showNotification(pageError, "busy", jvT("ui.fcc53388888f"));
      deleteButton.disabled = true;
      const originalLabel = deleteButton.textContent;
      deleteButton.textContent = jvT("ui.fcc53388888f");
      try {
        const payload = await postDelete("/api/new-backups/delete/plan", ids);
        if (generation !== filterGeneration) return;
        reviewedIDs = [...ids];
        renderPlan(payload);
        jvOpenPopup(dialog);
        confirmationSlider?.focus();
      } catch (error) {
        showNotification(pageError, "error", error.message);
      } finally {
        if (pageError?.dataset.notification === "busy") clearError(pageError);
        deleteButton.textContent = originalLabel;
        updateSelection();
      }
    });

    function closeDialog() {
      if (deleteApplying) return;
      reviewedPlan = null;
      reviewedIDs = [];
      clearError(dialogError);
      dialog?.close();
    }

    cancelButton?.addEventListener("click", closeDialog);

    applyButton?.addEventListener("click", async () => {
      if (!reviewedPlan || reviewedIDs.length === 0) return;
      const entered = confirmation?.value || "";
      if (entered !== reviewedPlan.confirmation) {
        showNotification(dialogError, "error", jvT("ui.5b034338b8f0"));
        confirmationSlider?.focus();
        return;
      }

      showNotification(dialogError, "busy", jvT("ui.43b5894c3e4e"));
      deleteApplying = true;
      applyButton.disabled = true;
      if (cancelButton) cancelButton.disabled = true;
      const originalLabel = applyButton.textContent;
      applyButton.textContent = jvT("ui.43b5894c3e4e");
      try {
        const payload = await postDelete("/api/new-backups/delete/apply", reviewedIDs, {
          fingerprint: reviewedPlan.fingerprint,
          confirmation: entered,
        });
        const deleted = Number(payload.deleted || reviewedPlan.count || 0);
        const workspaceURL = "/workspace/backups?result=deleted&count=" + encodeURIComponent(String(deleted)) + (root.dataset?.selectedServerId ? "&server=" + encodeURIComponent(root.dataset.selectedServerId) : "");
        if (window.JustVoxelBackupsWorkspace?.reload) {
          await window.JustVoxelBackupsWorkspace.reload(workspaceURL);
        } else {
          throw new Error(jvT("ui.78fafe880a44"));
        }
      } catch (error) {
        deleteApplying = false;
        showNotification(dialogError, "error", error.message);
        if (cancelButton) cancelButton.disabled = false;
        applyButton.disabled = false;
        applyButton.textContent = originalLabel;
      }
    });

    const destinationForm = root.querySelector("[data-backup-destination-form]");
    if (destinationForm) {
      const destinationType = destinationForm.querySelector("[data-backup-destination-type]");
      const destinationKinds = [...destinationForm.querySelectorAll("[data-backup-destination-kind]")];
      const destinationDevice = destinationForm.querySelector("[data-backup-destination-device]");
      const destinationInput = (name, kind) => destinationForm.querySelector(`[data-backup-destination-${name}="${kind}"]`);

      function updateDestinationPartition(force) {
        if (!destinationDevice?.value) return;
        const option = destinationDevice.selectedOptions[0];
        const mount = destinationInput("mount", "partition");
        const path = destinationInput("path", "partition");
        const mountedAt = option?.dataset.mountpoint || "";
        const targetMount = mountedAt || mount?.value || "/var/mnt/justvoxel-backup";
        if (mount && (force || !mount.value)) mount.value = targetMount;
        if (path && (force || !path.value)) path.value = targetMount.replace(/\/$/, "") + "/backups";
      }

      function updateDestinationNetwork(kind, force) {
        const mount = destinationInput("mount", kind);
        const path = destinationInput("path", kind);
        if (mount && !mount.value) mount.value = "/var/mnt/justvoxel-backup";
        if (path && (force || !path.value)) path.value = (mount?.value || "/var/mnt/justvoxel-backup").replace(/\/$/, "") + "/backups";
      }

      function showDestinationKind() {
        const kind = destinationType?.value || "system";
        destinationKinds.forEach((section) => {
          const active = section.dataset.backupDestinationKind === kind;
          section.hidden = !active;
          section.querySelectorAll("input,select").forEach((input) => { input.disabled = !active; });
        });
        if (kind === "partition") updateDestinationPartition(false);
        if (kind === "nfs" || kind === "smb") updateDestinationNetwork(kind, false);
      }

      destinationType?.addEventListener("change", () => {
        showDestinationKind();
        const kind = destinationType.value;
        if (kind === "partition") updateDestinationPartition(true);
        if (kind === "nfs" || kind === "smb") updateDestinationNetwork(kind, true);
      });
      destinationDevice?.addEventListener("change", () => updateDestinationPartition(true));
      ["nfs", "smb"].forEach((kind) => destinationInput("mount", kind)?.addEventListener("change", () => updateDestinationNetwork(kind, true)));
      showDestinationKind();
    }

    const reviewSections = [...root.querySelectorAll(".backup-restore-review,.backup-automatic-review,.backup-destination-review")];
    reviewSections.forEach((section) => {
      if (section.closest("[data-backup-review-dialog]")) return;
      const reviewDialog = document.createElement("dialog");
      reviewDialog.className = "jv-popup backup-workflow-review-dialog";
      reviewDialog.dataset.backupReviewDialog = "true";
      const oldHeading = section.querySelector(".section-heading");
      const category = oldHeading.querySelector(".eyebrow").textContent;
      const title = document.createElement("h2");
      title.textContent = oldHeading.querySelector("h2, h3").textContent;
      reviewDialog.setAttribute("aria-label", title.textContent);
      const badge = oldHeading.querySelector(".badge");
      oldHeading.remove();

      const form = section.querySelector("form");
      const actions = form?.querySelector(".action-row") || document.createElement("div");
      let close = actions.querySelector("a");
      if (!close) {
        close = document.createElement("button");
        close.className = "secondary";
        close.type = "button";
        close.textContent = jvT("ui.7d9eb7acb13e");
        actions.prepend(close);
      }
      close.dataset.backupWorkflowReviewClose = "true";
      close.dataset.popupDismiss = "";
      close.addEventListener("click", event => {
        if (reviewDialog.dataset.busy === "true") {
          event.preventDefault();
          event.stopPropagation();
          return;
        }
        form?.reset();
        reviewDialog.close();
      });
      const card = form || document.createElement("div");
      form?.remove();
      actions.remove();
      const body = jvPopupFrame(card, jvPopupHeader(category, title), actions,
        ...[badge].filter(Boolean), ...section.childNodes, ...card.childNodes);
      body.classList.add(...section.classList);
      reviewDialog.append(card);
      section.remove();
      root.append(reviewDialog);
      jvOpenPopup(reviewDialog);
    });
  }

  window.JustVoxelNewBackups = { init: initNewBackups };
  const initialRoot = document.querySelector("[data-backups-workspace-root]");
  if (initialRoot) initNewBackups(initialRoot);
})();
