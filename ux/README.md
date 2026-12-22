# rulebook-ux

React components that show a rulebook card to the person who decides. `Card`
shows one card with its buttons. `CardFeed` shows a list, and also the loading,
error, and empty states. They need React 18 or later and no other framework.

The package is marked private and is not on npm.

Copyright 2026 Enoram Inc., under the [Apache License 2.0](../LICENSE).

```tsx
import { CardFeed, en } from "@enoraminc/rulebook-ux";
import "@enoraminc/rulebook-ux/styles.css";

<CardFeed
  status="ready"
  cards={cards} // ActionCard[] from your server
  strings={en} // or id (Indonesian), or your own CardStrings
  onAct={async (card, verb, note) => sendToServer(card, verb, note)}
  onSettled={() => refetch()}
/>;
```

`onAct` returns `true` once your server has recorded the decision. If it returns
`false` or throws, the card stays as it was and keeps any text typed. Showing the
error is up to you.

## Good to know

- The server decides. A browser's clock can be wrong and its requests can be
  forged, so pass every decision through `card.Act` on the server.
- An expired card shows no buttons, and neither does a card whose expiry cannot
  be read. The Go package is less strict: it still lets a person hold or reject
  an expired card.
- The expiry is checked when the card is drawn and again on each tap. No timer
  redraws the card at the moment it expires.
- Hold, reject, and answer each open a text box, because the server refuses them
  without a text. For a held card, pass the question in `extras.question`.
- After Cancel, Send, or a refusal, the focus returns to the button that was used.
  If a refused note keeps its text box open, the focus goes to the text box. If the
  buttons are gone, it goes to the message in their place.
- `Card` and `CardFeed` are marked `"use client"` for React Server Components.
- `src/wire.ts` is a copy of `../schema/card.ts`, and a test compares them.
- To change the look, override the `--rb-*` properties on `.rb-card`.

## Develop

```bash
npm ci
npm run typecheck
npm test
npm run build
npm run test:node   # plain Node can import the result
```
