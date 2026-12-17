'use client';

import { useParams } from 'next/navigation';
import { ServerDetail } from './server-detail';

export default function ServerPage() {
  const params = useParams<{ id: string }>();
  return <ServerDetail id={params.id} />;
}
