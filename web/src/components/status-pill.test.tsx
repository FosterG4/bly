import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { StatusPill } from './status-pill';
import { Notice, EmptyState, ErrorState } from './ui/feedback';

describe('StatusPill', () => {
  it('shows a word and an icon, never color alone', () => {
    const { container } = render(<StatusPill status="awaiting_confirm" />);
    expect(screen.getByText('awaiting confirm')).toBeInTheDocument();
    expect(container.querySelector('svg')).not.toBeNull();
  });
  it('renders custom labels as text', () => {
    render(<StatusPill status="healthy" label="Healthy" />);
    expect(screen.getByText('Healthy')).toBeInTheDocument();
  });
});

describe('Feedback states', () => {
  it('renders notices with a status role', () => {
    render(<Notice tone="ok">Saved</Notice>);
    expect(screen.getByRole('status')).toHaveTextContent('Saved');
  });
  it('renders an empty state', () => {
    render(<EmptyState title="Nothing here" description="Try again later" />);
    expect(screen.getByText('Nothing here')).toBeInTheDocument();
    expect(screen.getByText('Try again later')).toBeInTheDocument();
  });
  it('renders an error state with retry', () => {
    render(<ErrorState message="Boom" onRetry={() => {}} />);
    expect(screen.getByRole('alert')).toHaveTextContent('Boom');
    expect(screen.getByRole('button', { name: /retry/i })).toBeInTheDocument();
  });
});
