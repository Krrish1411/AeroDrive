import { Component, type ReactNode } from 'react';

interface ErrorBoundaryProps {
  children: ReactNode;
  scope?: string;
}

interface ErrorBoundaryState {
  hasError: boolean;
  message: string;
}

export class ErrorBoundary extends Component<ErrorBoundaryProps, ErrorBoundaryState> {
  state: ErrorBoundaryState = { hasError: false, message: '' };

  static getDerivedStateFromError(error: Error): ErrorBoundaryState {
    return {
      hasError: true,
      message: error?.message || 'Unexpected rendering error.',
    };
  }

  private handleRetry = () => {
    this.setState({ hasError: false, message: '' });
  };

  private handleReload = () => {
    if (typeof window !== 'undefined') window.location.reload();
  };

  render() {
    if (!this.state.hasError) return this.props.children;
    const isRoot = this.props.scope === 'root';
    return (
      <div
        role="alert"
        className={`flex flex-col items-center justify-center gap-3 p-6 text-center bg-canvas text-ink ${
          isRoot ? 'min-h-screen' : 'flex-1 min-h-[240px]'
        }`}
      >
        <h2 className="text-base font-semibold text-ink">
          {isRoot ? 'Something went wrong' : 'This view failed to load'}
        </h2>
        <p className="max-w-md text-xs text-ink-2 break-words">{this.state.message}</p>
        <div className="flex items-center gap-2 pt-1">
          <button
            type="button"
            onClick={this.handleRetry}
            className="min-h-[40px] rounded-xl px-4 text-xs font-medium bg-surface border border-[var(--border-subtle)] hover:bg-hover text-ink"
          >
            Retry
          </button>
          <button
            type="button"
            onClick={this.handleReload}
            className="min-h-[40px] rounded-xl px-4 text-xs font-medium bg-drive text-canvas hover:opacity-90"
          >
            Reload App
          </button>
        </div>
      </div>
    );
  }
}
