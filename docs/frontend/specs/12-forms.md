# 12 — Forms

> **Status: design proposal** — see [`../README.md`](../README.md).

Garmi provides built-in signal-backed form management across Web and Mobile.

## Signal-backed forms

```gtx
<script type="ts">
import { createForm, validators } from '@garmi/forms';

const loginForm = createForm({
  email: ['', [validators.required(), validators.email()]],
  password: ['', [validators.required(), validators.minLength(8)]],
});

async function handleSubmit() {
  if (!loginForm.valid()) {
    loginForm.markAllTouched();
    return;
  }
  await loginForm.submit(async (values) => {
    await fetch('/api/login', { method: 'POST', body: JSON.stringify(values) });
  });
}
</script>

<template>
  <form [form]="loginForm" (submit.prevent)="handleSubmit()">
    <label>
      Email
      <input type="email" [field]="loginForm.email" />
    </label>
    @if (loginForm.email.touched() && loginForm.email.errors()) {
      <span class="error">{{ loginForm.email.errors()[0].message }}</span>
    }

    <label>
      Password
      <input type="password" [field]="loginForm.password" />
    </label>

    <button type="submit" [disabled]="loginForm.submitting()">Sign In</button>
  </form>
</template>
```

## Field arrays

`createFieldArray()` manages repeatable field groups with `.push()`, `.remove(index)` and `.move(from, to)`:

```typescript
const phones = createFieldArray([{ number: '' }, { number: '' }]);
phones.push({ number: '' });
phones.remove(0);
phones.move(0, 1);
```

## CSS state classes

Auto-applied:

- `.gtx-valid`
- `.gtx-invalid`
- `.gtx-touched`
- `.gtx-dirty`
- `.gtx-pending`

Plus `aria-invalid` on Web.

## Progressive enhancement

In `mvc` mode with a Go page handler, `[form]` emits `method="POST"` and `name` attributes so forms submit natively before JS hydrates. The POST is dispatched to the page's `action()` ([11-routing.md](11-routing.md)).

## Navigation guard

`onBeforeNavigate` can cancel a transition while a form is dirty:

```typescript
onBeforeNavigate((to, from, cancel) => {
  if (loginForm.dirty() && !confirm('Discard changes?')) cancel();
});
```

## Go forms

Go components use `github.com/fessalonline/garmi/pkg/gtx/forms`; see [`../runtime/gtx-go-api.md`](../runtime/gtx-go-api.md) §5.
