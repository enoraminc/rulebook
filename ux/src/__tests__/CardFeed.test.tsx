import { render, screen } from "@testing-library/react";
import { userEvent } from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { CardFeed } from "../CardFeed.js";
import { en } from "../locale/en.js";
import { id } from "../locale/id.js";
import { makeCard } from "./fixtures.js";

const noopAct = () => Promise.resolve(true);

describe("CardFeed", () => {
  it("loading state", () => {
    render(<CardFeed status="loading" cards={[]} strings={en} onAct={noopAct} />);
    expect(screen.getByText("Loading cards…")).toBeInTheDocument();
  });

  it("error state shows the host's error text", () => {
    render(
      <CardFeed
        status="error"
        error="HTTP 502"
        cards={[]}
        strings={en}
        onAct={noopAct}
      />,
    );
    expect(screen.getByText(/HTTP 502/)).toBeInTheDocument();
  });

  it("error state falls back to the pack's feedError when no detail is given", () => {
    render(<CardFeed status="error" cards={[]} strings={en} onAct={noopAct} />);
    expect(screen.getByText("Could not load the cards")).toBeInTheDocument();
  });

  it("empty state in English and Indonesian", () => {
    const { rerender } = render(
      <CardFeed status="ready" cards={[]} strings={en} onAct={noopAct} />,
    );
    expect(screen.getByText("Nothing needs your decision")).toBeInTheDocument();
    rerender(<CardFeed status="ready" cards={[]} strings={id} onAct={noopAct} />);
    expect(screen.getByText("Tidak ada yang perlu Anda putuskan")).toBeInTheDocument();
  });

  it("renders a Card per entry and routes onAct with the card", async () => {
    const onAct = vi.fn().mockResolvedValue(true);
    const a = makeCard({ id: "card-a", title: "Card A" });
    const b = makeCard({ id: "card-b", title: "Card B" });
    render(<CardFeed status="ready" cards={[a, b]} strings={en} onAct={onAct} />);
    expect(screen.getByText("Card A")).toBeInTheDocument();
    expect(screen.getByText("Card B")).toBeInTheDocument();
    const approves = screen.getAllByRole("button", { name: "Approve" });
    expect(approves).toHaveLength(2);
    await userEvent.click(approves[1]);
    expect(onAct).toHaveBeenCalledExactlyOnceWith(b, "bless", undefined);
    expect(await screen.findByText("APPROVED")).toBeInTheDocument();
  });

  it("passes extras through extrasFor", () => {
    const a = makeCard({ id: "card-a" });
    render(
      <CardFeed
        status="ready"
        cards={[a]}
        extrasFor={(c) => ({ persona: { initials: "EA", name: `P-${c.id}` } })}
        strings={en}
        onAct={noopAct}
      />,
    );
    expect(screen.getByText("P-card-a")).toBeInTheDocument();
  });
});
