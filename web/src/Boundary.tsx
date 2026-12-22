import { Component, type ReactNode } from "react";
import { t } from "./i18n";
import { PageHeader } from "./ui";

/** Keeps the navigation when a page throws, and shows a short message in the page's place. */
export class PageBoundary extends Component<{ title: string; target: string; children: ReactNode }, { failed: boolean }> {
  state = { failed: false };
  static getDerivedStateFromError() {
    return { failed: true };
  }
  render() {
    const { title, target, children } = this.props;
    if (!this.state.failed) return children;
    return (
      <main id={target} tabIndex={-1}>
        <PageHeader title={title} />
        <div className="card card-body" role="alert">
          <p>{t.pageFailed}</p>
          <div className="buttons">
            <button type="button" className="primary" onClick={() => location.reload()}>
              {t.pageReload}
            </button>
          </div>
        </div>
      </main>
    );
  }
}
