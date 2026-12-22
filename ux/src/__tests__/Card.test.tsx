import { act, fireEvent, render, screen } from "@testing-library/react";
import { userEvent } from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { Card } from "../Card.js";
import { en } from "../locale/en.js";
import { id } from "../locale/id.js";
import { makeCard } from "./fixtures.js";

const noopAct = () => Promise.resolve(true);

describe("Card anatomy", () => {
  it("renders severity label, title, facts, verbs, and id footer", () => {
    render(<Card card={makeCard()} strings={en} onAct={noopAct} />);
    expect(screen.getByText("NEEDS ACTION")).toBeInTheDocument();
    expect(
      screen.getByText("Pay 1,250 to the office supplier"),
    ).toBeInTheDocument();
    expect(screen.getByText("Budget remaining: 18,200")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Approve" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Hold" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Reject" })).toBeInTheDocument();
    expect(screen.getByText(/card-001/)).toBeInTheDocument();
  });

  it("renders at most three facts even if handed more", () => {
    render(
      <Card
        card={makeCard({ facts: ["one", "two", "three", "four"] })}
        strings={en}
        onAct={noopAct}
      />,
    );
    expect(screen.getByText("three")).toBeInTheDocument();
    expect(screen.queryByText("four")).not.toBeInTheDocument();
  });

  it("only offers the verbs the card lists", () => {
    render(
      <Card card={makeCard({ verbs: ["reject"] })} strings={en} onAct={noopAct} />,
    );
    expect(screen.queryByRole("button", { name: "Approve" })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Reject" })).toBeInTheDocument();
  });

  it("renders extras when supplied: persona, amount, mode chip, cited policy, state", () => {
    render(
      <Card
        card={makeCard()}
        extras={{
          persona: { initials: "EA", name: "Example Agent", kind: "purchasing" },
          amountLabel: "Rp 1.250",
          mode: "propose",
          cited: ["Pembelian di atas Rp 1.000 perlu disetujui"],
          state: "prepared",
        }}
        strings={id}
        onAct={noopAct}
      />,
    );
    expect(screen.getByText("Example Agent")).toBeInTheDocument();
    expect(screen.getByText("Rp 1.250")).toBeInTheDocument();
    expect(screen.getByText("DIUSULKAN")).toBeInTheDocument();
    expect(screen.getByText(/Pembelian di atas/)).toBeInTheDocument();
    expect(screen.getByText(/prepared/)).toBeInTheDocument();
  });

  it("renders the Indonesian verbs", () => {
    render(<Card card={makeCard()} strings={id} onAct={noopAct} />);
    expect(screen.getByRole("button", { name: "Setujui" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Tunda" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Tolak" })).toBeInTheDocument();
  });
});

describe("Card verbs", () => {
  it("bless fires onAct('bless') on one tap", async () => {
    const user = userEvent.setup();
    const onAct = vi.fn().mockResolvedValue(true);
    render(<Card card={makeCard()} strings={en} onAct={onAct} />);
    await user.click(screen.getByRole("button", { name: "Approve" }));
    expect(onAct).toHaveBeenCalledExactlyOnceWith("bless", undefined);
  });

  it("busy lock: a second tap while the first is in flight does nothing", async () => {
    const user = userEvent.setup();
    let release!: (v: boolean) => void;
    const onAct = vi
      .fn()
      .mockReturnValue(new Promise<boolean>((r) => (release = r)));
    render(<Card card={makeCard()} strings={en} onAct={onAct} />);
    const approve = screen.getByRole("button", { name: "Approve" });
    await user.click(approve);
    await user.click(approve); // disabled while busy
    expect(onAct).toHaveBeenCalledTimes(1);
    await act(async () => release(true));
  });

  it("hold opens a composer and requires a non-empty question", async () => {
    const user = userEvent.setup();
    const onAct = vi.fn().mockResolvedValue(true);
    render(<Card card={makeCard()} strings={en} onAct={onAct} />);
    await user.click(screen.getByRole("button", { name: "Hold" }));
    const send = screen.getByRole("button", { name: "Send" });
    expect(send).toBeDisabled(); // empty note cannot fire
    await user.type(screen.getByPlaceholderText("Your question…"), "why now?");
    await user.click(send);
    expect(onAct).toHaveBeenCalledExactlyOnceWith("hold", "why now?");
  });

  it("reject requires a reason and fires onAct('reject', reason)", async () => {
    const user = userEvent.setup();
    const onAct = vi.fn().mockResolvedValue(true);
    render(<Card card={makeCard()} strings={en} onAct={onAct} />);
    await user.click(screen.getByRole("button", { name: "Reject" }));
    await user.type(
      screen.getByPlaceholderText("Reason (required)"),
      "duplicate invoice",
    );
    await user.click(screen.getByRole("button", { name: "Send" }));
    expect(onAct).toHaveBeenCalledExactlyOnceWith("reject", "duplicate invoice");
  });

  it("a failed act keeps the composer open with the note intact", async () => {
    const user = userEvent.setup();
    const onAct = vi.fn().mockResolvedValue(false);
    render(<Card card={makeCard()} strings={en} onAct={onAct} />);
    await user.click(screen.getByRole("button", { name: "Hold" }));
    await user.type(screen.getByPlaceholderText("Your question…"), "hm?");
    await user.click(screen.getByRole("button", { name: "Send" }));
    expect(screen.getByPlaceholderText("Your question…")).toHaveValue("hm?");
  });

  it("cancel closes the composer without acting", async () => {
    const user = userEvent.setup();
    const onAct = vi.fn().mockResolvedValue(true);
    render(<Card card={makeCard()} strings={en} onAct={onAct} />);
    await user.click(screen.getByRole("button", { name: "Hold" }));
    await user.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.queryByPlaceholderText("Your question…")).not.toBeInTheDocument();
    expect(onAct).not.toHaveBeenCalled();
  });

  it("a rejecting onAct degrades to failure: card unlocks, composer stays, nothing escapes", async () => {
    const user = userEvent.setup();
    const onAct = vi.fn().mockRejectedValue(new Error("network down"));
    render(<Card card={makeCard()} strings={en} onAct={onAct} />);
    await user.click(screen.getByRole("button", { name: "Hold" }));
    await user.type(screen.getByPlaceholderText("Your question…"), "hm?");
    await user.click(screen.getByRole("button", { name: "Send" }));
    expect(screen.getByPlaceholderText("Your question…")).toHaveValue("hm?");
    expect(screen.getByRole("button", { name: "Send" })).toBeEnabled();
  });
});

describe("Card text box", () => {
  it("answer needs a text, and sends it", async () => {
    const user = userEvent.setup();
    const onAct = vi.fn().mockResolvedValue(true);
    render(<Card card={makeCard({ verbs: ["answer"] })} strings={en} onAct={onAct} />);
    await user.click(screen.getByRole("button", { name: "Answer" }));
    expect(onAct).not.toHaveBeenCalled();
    await user.type(screen.getByRole("textbox", { name: "Your answer…" }), "the cheapest one");
    await user.click(screen.getByRole("button", { name: "Send" }));
    expect(onAct).toHaveBeenCalledExactlyOnceWith("answer", "the cheapest one");
  });

  it("shows the question of a held card", () => {
    render(
      <Card
        card={makeCard({ verbs: ["answer"] })}
        extras={{ question: "Why this supplier?" }}
        strings={en}
        onAct={noopAct}
      />,
    );
    expect(screen.getByText("Why this supplier?")).toBeInTheDocument();
  });

  it("gets the focus when it opens, also when another button switches it", async () => {
    const user = userEvent.setup();
    render(<Card card={makeCard()} strings={en} onAct={noopAct} />);
    await user.click(screen.getByRole("button", { name: "Hold" }));
    expect(screen.getByRole("textbox")).toHaveFocus();
    await user.click(screen.getByRole("button", { name: "Reject" }));
    expect(screen.getByRole("textbox", { name: "Reason (required)" })).toHaveFocus();
  });

  it("is announced by its button only", async () => {
    const user = userEvent.setup();
    render(<Card card={makeCard()} strings={en} onAct={noopAct} />);
    const hold = screen.getByRole("button", { name: "Hold" });
    expect(hold).toHaveAttribute("aria-expanded", "false");
    await user.click(hold);
    expect(hold).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByRole("button", { name: "Reject" })).toHaveAttribute("aria-expanded", "false");
    expect(screen.getByRole("button", { name: "Approve" })).not.toHaveAttribute("aria-expanded");
  });
});

describe("Card focus", () => {
  async function openAndSend(onAct: () => Promise<boolean>, verb: string) {
    const user = userEvent.setup();
    render(<Card card={makeCard()} strings={en} onAct={onAct} />);
    await user.click(screen.getByRole("button", { name: verb }));
    await user.type(screen.getByRole("textbox"), "why now?");
    await user.click(screen.getByRole("button", { name: "Send" }));
  }

  it("returns to the button after Cancel", async () => {
    const user = userEvent.setup();
    render(<Card card={makeCard()} strings={en} onAct={noopAct} />);
    await user.click(screen.getByRole("button", { name: "Hold" }));
    await user.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.getByRole("button", { name: "Hold" })).toHaveFocus();
  });

  it("returns to the button after Send", async () => {
    await openAndSend(() => Promise.resolve(true), "Hold");
    expect(screen.getByRole("button", { name: "Hold" })).toHaveFocus();
  });

  it("goes to the text box after a refused note, and keeps the text", async () => {
    await openAndSend(() => Promise.resolve(false), "Hold");
    expect(screen.getByRole("textbox")).toHaveFocus();
    expect(screen.getByRole("textbox")).toHaveValue("why now?");
  });

  it("returns to the button after a refused approval", async () => {
    const user = userEvent.setup();
    render(<Card card={makeCard()} strings={en} onAct={() => Promise.resolve(false)} />);
    await user.click(screen.getByRole("button", { name: "Approve" }));
    expect(screen.getByRole("button", { name: "Approve" })).toHaveFocus();
  });

  it("returns to the button after a refused approval, also with a text box open", async () => {
    const user = userEvent.setup();
    render(<Card card={makeCard()} strings={en} onAct={() => Promise.resolve(false)} />);
    await user.click(screen.getByRole("button", { name: "Hold" }));
    await user.click(screen.getByRole("button", { name: "Approve" }));
    expect(screen.getByRole("button", { name: "Approve" })).toHaveFocus();
  });

  it("goes to the stamp when the buttons are gone", async () => {
    await openAndSend(() => Promise.resolve(true), "Reject");
    expect(screen.getByText("REJECTED")).toHaveFocus();
  });

  it("goes to the message when the card expires on a tap", async () => {
    const user = userEvent.setup();
    let time = new Date("2026-07-16T12:00:00Z");
    render(
      <Card
        card={makeCard({ expiresAt: "2026-07-16T12:00:01Z" })}
        strings={en}
        onAct={noopAct}
        now={() => time}
      />,
    );
    time = new Date("2026-07-16T12:00:01Z");
    await user.click(screen.getByRole("button", { name: "Approve" }));
    expect(screen.getByText("Expired: this card can no longer be approved")).toHaveFocus();
  });

  it("stays where the person has moved it", async () => {
    const user = userEvent.setup();
    let release!: (v: boolean) => void;
    render(
      <>
        <Card card={makeCard()} strings={en} onAct={() => new Promise((r) => (release = r))} />
        <input aria-label="elsewhere" />
      </>,
    );
    await user.click(screen.getByRole("button", { name: "Approve" }));
    await user.click(screen.getByLabelText("elsewhere"));
    await act(async () => release(false));
    expect(screen.getByLabelText("elsewhere")).toHaveFocus();
  });
});

describe("Card double submit", () => {
  it("sends once when the form is submitted twice in the same moment", async () => {
    const user = userEvent.setup();
    const onAct = vi.fn().mockResolvedValue(true);
    const { container } = render(<Card card={makeCard()} strings={en} onAct={onAct} />);
    await user.click(screen.getByRole("button", { name: "Hold" }));
    await user.type(screen.getByRole("textbox"), "why now?");
    const form = container.querySelector("form")!;
    await act(async () => {
      fireEvent.submit(form);
      fireEvent.submit(form);
    });
    expect(onAct).toHaveBeenCalledTimes(1);
  });

  it("sends once when the form is submitted again while the first is on its way", async () => {
    const user = userEvent.setup();
    let release!: (v: boolean) => void;
    const onAct = vi.fn().mockReturnValue(new Promise<boolean>((r) => (release = r)));
    const { container } = render(<Card card={makeCard()} strings={en} onAct={onAct} />);
    await user.click(screen.getByRole("button", { name: "Hold" }));
    await user.type(screen.getByRole("textbox"), "why now?");
    const form = container.querySelector("form")!;
    fireEvent.submit(form);
    fireEvent.submit(form);
    expect(onAct).toHaveBeenCalledTimes(1);
    await act(async () => release(false));
    fireEvent.submit(form); // a refused decision can be sent again
    expect(onAct).toHaveBeenCalledTimes(2);
    await act(async () => {});
  });

  it("takes no second decision while the stamp shows", async () => {
    const user = userEvent.setup();
    const onAct = vi.fn().mockResolvedValue(true);
    const { container } = render(<Card card={makeCard()} strings={en} onAct={onAct} />);
    const approve = screen.getByRole("button", { name: "Approve" });
    await user.click(approve);
    fireEvent.click(approve);
    expect(container.querySelector("form, button")).toBeNull();
    expect(onAct).toHaveBeenCalledTimes(1);
  });
});

describe("Card expiry and stamp", () => {
  const frozen = () => new Date("2026-07-16T12:00:00Z");

  it("an expired card offers no buttons", () => {
    const onAct = vi.fn();
    render(
      <Card
        card={makeCard({ expiresAt: "2026-07-16T11:59:59Z" })}
        strings={en}
        onAct={onAct}
        now={frozen}
      />,
    );
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
    expect(
      screen.getByText("Expired: this card can no longer be approved"),
    ).toBeInTheDocument();
  });

  it("a card expiring in the future still offers verbs", () => {
    render(
      <Card
        card={makeCard({ expiresAt: "2026-07-16T12:00:01Z" })}
        strings={en}
        onAct={() => Promise.resolve(true)}
        now={frozen}
      />,
    );
    expect(screen.getByRole("button", { name: "Approve" })).toBeInTheDocument();
  });

  it("a card that expires while on screen refuses the tap and shows it", async () => {
    let time = new Date("2026-07-16T12:00:00Z");
    const onAct = vi.fn().mockResolvedValue(true);
    render(
      <Card
        card={makeCard({ expiresAt: "2026-07-16T12:00:01Z" })}
        strings={en}
        onAct={onAct}
        now={() => time}
      />,
    );
    const approve = screen.getByRole("button", { name: "Approve" });
    time = new Date("2026-07-16T12:00:01Z");
    await userEvent.click(approve);
    expect(onAct).not.toHaveBeenCalled();
    expect(
      screen.getByText("Expired: this card can no longer be approved"),
    ).toBeInTheDocument();
  });

  it("bless success shows the stamp, then settles after the delay", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const user = userEvent.setup({
        advanceTimers: vi.advanceTimersByTime.bind(vi),
      });
      const onSettled = vi.fn();
      render(
        <Card
          card={makeCard()}
          strings={en}
          onAct={() => Promise.resolve(true)}
          onSettled={onSettled}
          settleDelayMs={600}
        />,
      );
      await user.click(screen.getByRole("button", { name: "Approve" }));
      expect(screen.getByText("APPROVED")).toBeInTheDocument();
      expect(screen.queryByRole("button")).not.toBeInTheDocument(); // verbs gone
      expect(onSettled).not.toHaveBeenCalled();
      vi.advanceTimersByTime(600);
      expect(onSettled).toHaveBeenCalledExactlyOnceWith("bless");
    } finally {
      vi.useRealTimers();
    }
  });

  it("the Indonesian pack stamps DISETUJUI", async () => {
    const user = userEvent.setup();
    render(
      <Card card={makeCard()} strings={id} onAct={() => Promise.resolve(true)} />,
    );
    await user.click(screen.getByRole("button", { name: "Setujui" }));
    expect(await screen.findByText("DISETUJUI")).toBeInTheDocument();
  });

  it("unmount during the stamp window cancels onSettled", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const user = userEvent.setup({
        advanceTimers: vi.advanceTimersByTime.bind(vi),
      });
      const onSettled = vi.fn();
      const { unmount } = render(
        <Card
          card={makeCard()}
          strings={en}
          onAct={() => Promise.resolve(true)}
          onSettled={onSettled}
          settleDelayMs={600}
        />,
      );
      await user.click(screen.getByRole("button", { name: "Approve" }));
      unmount();
      vi.advanceTimersByTime(600);
      expect(onSettled).not.toHaveBeenCalled();
    } finally {
      vi.useRealTimers();
    }
  });

  it("a card with an unparseable expiresAt fails closed (treated as expired)", () => {
    render(
      <Card
        card={makeCard({ expiresAt: "not-a-date" })}
        strings={en}
        onAct={vi.fn()}
      />,
    );
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
    expect(
      screen.getByText("Expired: this card can no longer be approved"),
    ).toBeInTheDocument();
  });
});
