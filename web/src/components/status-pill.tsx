import { CheckCircle2, CircleDashed, AlertTriangle, XCircle, Clock } from 'lucide-react';
import { Badge, statusTone } from './ui/badge';

export function StatusPill({ status, label }: { status: string; label?: string }) {
  const tone = statusTone(status);
  const Icon =
    tone === 'ok' ? CheckCircle2 : tone === 'bad' ? XCircle : tone === 'warn' ? (status === 'pending' || status === 'awaiting_confirm' ? Clock : AlertTriangle) : CircleDashed;
  return (
    <Badge tone={tone}>
      <Icon className="h-3 w-3" aria-hidden />
      {label ?? status.replace(/_/g, ' ')}
    </Badge>
  );
}
