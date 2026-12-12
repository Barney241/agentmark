import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ReceivablesReport } from "./ReceivablesReport";

const jsonResponse = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

describe("ReceivablesReport", () => {
  it("shows a loading message, then the invoices", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        jsonResponse([
          {
            invoiceId: "inv_1",
            number: "INV-0001",
            customerId: "cus_1",
            customerName: "Globex Supply",
            issuedAt: "2026-01-01",
            dueAt: "2026-02-01",
            status: "open",
            amountCents: 125_000,
            paidCents: 25_000,
            outstandingCents: 100_000,
            creditCents: 0,
          },
        ]),
      ),
    );
    render(<ReceivablesReport account="acme-wholesale" />);
    expect(screen.getByRole("status")).toHaveTextContent(/loading/i);
    expect(await screen.findByText("Globex Supply")).toBeInTheDocument();
    expect(screen.getByText("1 invoice")).toBeInTheDocument();
  });

  it("tells the user when the report cannot be loaded", async () => {
    vi.stubGlobal("fetch", vi.fn(async () => jsonResponse({ error: "boom" }, 500)));
    vi.spyOn(console, "error").mockImplementation(() => {});
    render(<ReceivablesReport account="acme-wholesale" />);
    expect(await screen.findByRole("alert")).toHaveTextContent(/could not load/i);
  });
});
