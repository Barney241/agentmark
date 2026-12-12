import { ReceivablesReport } from "./receivables/ReceivablesReport";

const accountFromLocation = () => new URLSearchParams(window.location.search).get("account") ?? "acme-wholesale";

export function App() {
  return (
    <main className="app">
      <header className="app-header">
        <span className="brand">Ledgerly</span>
        <nav aria-label="Reports">
          <a href="/" aria-current="page">
            Receivables
          </a>
        </nav>
      </header>
      <ReceivablesReport account={accountFromLocation()} />
    </main>
  );
}
