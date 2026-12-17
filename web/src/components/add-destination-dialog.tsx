'use client';

import * as React from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { toast } from 'sonner';
import { api, ApiError } from '@/lib/api';
import { Button } from './ui/button';
import { Dialog, DialogContent } from './ui/dialog';
import { Input, Label, Select } from './ui/input';
import { Notice } from './ui/feedback';

const DEFAULT_PORTS: Record<string, string> = { ftp: '21', sftp: '22', ssh: '22' };

export function AddDestinationDialog({
  open,
  onOpenChange,
  serverId,
  serverName,
}: {
  open: boolean;
  onOpenChange: (v: boolean) => void;
  serverId: string;
  serverName: string;
}) {
  const qc = useQueryClient();
  const [name, setName] = React.useState('');
  const [type, setType] = React.useState('ftp');
  const [hostname, setHostname] = React.useState('');
  const [port, setPort] = React.useState('21');
  const [username, setUsername] = React.useState('');
  const [password, setPassword] = React.useState('');
  const [path, setPath] = React.useState('/backup');
  const [limit, setLimit] = React.useState('95');
  const [error, setError] = React.useState('');

  React.useEffect(() => {
    if (open) {
      setName('');
      setType('ftp');
      setHostname('');
      setPort('21');
      setUsername('');
      setPassword('');
      setPath('/backup');
      setLimit('95');
      setError('');
    }
  }, [open]);

  const create = useMutation({
    mutationFn: () =>
      api.createCommand(serverId, {
        type: 'add_destination',
        destination: {
          name: name.trim(),
          type,
          hostname: hostname.trim(),
          port: port.trim(),
          username: username.trim(),
          password,
          backup_location: path.trim(),
          disk_limit_percent: limit.trim(),
        },
      }),
    onSuccess: () => {
      toast.success(`Adding backup server "${name.trim()}" — the agent will test the connection in Backuply and report back on the Commands tab.`);
      void qc.invalidateQueries({ queryKey: ['commands'] });
      onOpenChange(false);
    },
    onError: (e) => setError(e instanceof ApiError ? e.message : 'Could not queue the add command'),
  });

  const submit = () => {
    setError('');
    if (!/^[A-Za-z0-9][A-Za-z0-9 _.-]{0,99}$/.test(name.trim())) return setError('Name is required (letters, digits, spaces, . _ -)');
    if (!hostname.trim()) return setError('Hostname is required');
    if (!/^\d+$/.test(port.trim()) || Number(port) < 1 || Number(port) > 65535) return setError('Port must be 1-65535');
    if (!username.trim()) return setError('Username is required');
    if (!password) return setError('Password is required');
    if (!path.trim().startsWith('/')) return setError('Path must be absolute (start with /)');
    const n = Number(limit);
    if (!/^\d+$/.test(limit.trim()) || n < 1 || n > 100) return setError('Disk limit must be 1-100');
    create.mutate();
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent title="Add backup server" description={`Creates a remote storage server in Backuply on ${serverName}. Credentials are sent encrypted to the agent and are never stored or shown again.`}>
        <div className="space-y-3">
          {error && <Notice tone="err">{error}</Notice>}
          <div>
            <Label htmlFor="dest-name">Name</Label>
            <Input id="dest-name" value={name} onChange={(e) => setName(e.target.value)} placeholder="Backup FTP" />
          </div>
          <div className="grid gap-3 sm:grid-cols-2">
            <div>
              <Label htmlFor="dest-type">Protocol</Label>
              <Select
                id="dest-type"
                value={type}
                onChange={(e) => {
                  const t = e.target.value;
                  setType(t);
                  setPort(DEFAULT_PORTS[t] ?? port);
                }}
              >
                <option value="ftp">FTP</option>
                <option value="sftp">SFTP</option>
                <option value="ssh">SSH (SFTP)</option>
              </Select>
            </div>
            <div>
              <Label htmlFor="dest-port">Port</Label>
              <Input id="dest-port" value={port} onChange={(e) => setPort(e.target.value)} />
            </div>
          </div>
          <div>
            <Label htmlFor="dest-host">Hostname</Label>
            <Input id="dest-host" value={hostname} onChange={(e) => setHostname(e.target.value)} placeholder="backup.example.com" />
          </div>
          <div className="grid gap-3 sm:grid-cols-2">
            <div>
              <Label htmlFor="dest-user">Username</Label>
              <Input id="dest-user" value={username} onChange={(e) => setUsername(e.target.value)} autoComplete="off" />
            </div>
            <div>
              <Label htmlFor="dest-pass">Password</Label>
              <Input id="dest-pass" type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="new-password" />
            </div>
          </div>
          <div className="grid gap-3 sm:grid-cols-2">
            <div>
              <Label htmlFor="dest-path">Backup location (path on server)</Label>
              <Input id="dest-path" value={path} onChange={(e) => setPath(e.target.value)} placeholder="/backup" />
            </div>
            <div>
              <Label htmlFor="dest-limit">Disk limit %</Label>
              <Input id="dest-limit" value={limit} onChange={(e) => setLimit(e.target.value)} />
            </div>
          </div>
          <div className="flex justify-end gap-2 pt-1">
            <Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
            <Button onClick={submit} disabled={create.isPending}>
              {create.isPending ? 'Queuing…' : 'Add backup server'}
            </Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}
