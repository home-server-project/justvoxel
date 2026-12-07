(() => {
  const form = document.querySelector('form[action="/login"], form[action="/login/two-factor"]');
  const submitButton = form?.querySelector('button[type="submit"]');
  if (!submitButton) return;

  let submitting = false;
  form.addEventListener("submit", (event) => {
    if (event.defaultPrevented) return;
    if (submitting) {
      event.preventDefault();
      return;
    }
    // The submit event happens only after native validation succeeds.
    submitting = true;
    // Allow another attempt if a later listener cancels the submission.
    setTimeout(() => {
      if (event.defaultPrevented) submitting = false;
    }, 0);
  });
  window.addEventListener("pageshow", (event) => {
    if (event.persisted) submitting = false;
  });

  form.querySelectorAll('input[name="username"], input[name="password"], input[name="code"]').forEach((input) => {
    input.addEventListener("keydown", (event) => {
      if (event.key !== "Enter" && event.code !== "NumpadEnter") return;
      // Some browsers report an IME commit as key code 229.
      if (event.defaultPrevented || event.isComposing || event.keyCode === 229) return;
      event.preventDefault();
      if (!event.repeat && !submitting) form.requestSubmit(submitButton);
    });
  });
})();
