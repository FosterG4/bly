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
  destinations = [],
}: {
  open: boolean;
  onOpenChange: (v: boolean) => void;
  serverId: string;
  serverName: string;
  destinations?: { id: string; name: string; type?: string }[];
}) {
  const qc = useQueryClient();
  const [name, setName] = React.useState('');
  const [type, setType] = React.useState('ftp');
  const [hostname, setHostname] = React.useState('');
  const [port, setPort] = React.useState('21');
  const [username, setUsername] = React.useState('');
  const [password, setPassword] = React.useState('');
  const [authMode, setAuthMode] = React.useState<'password' | 'key'>('password');
  const [sshKey, setSshKey] = React.useState('');
  const [sshKeyPass, setSshKeyPass] = React.useState('');
  const [awsEndpoint, setAwsEndpoint] = React.useState('');
  const [awsRegion, setAwsRegion] = React.useState('');
  const [awsBucket, setAwsBucket] = React.useState('');
  const [awsKey, setAwsKey] = React.useState('');
  const [awsSecret, setAwsSecret] = React.useState('');
  const [path, setPath] = React.useState('/backup');
  const [limit, setLimit] = React.useState('95');
  const [sourceId, setSourceId] = React.useState('new');
  const [error, setError] = React.useState('');

  React.useEffect(() => {
    if (open) {
      setName('');
      setType('ftp');
      setHostname('');
      setPort('21');
      setUsername('');
      setPassword('');
      setAuthMode('password');
      setSshKey('');
      setSshKeyPass('');
      setAwsEndpoint('');
      setAwsRegion('');
      setAwsBucket('');
      setAwsKey('');
      setAwsSecret('');
      setPath('/backup');
      setLimit('95');
      setSourceId('new');
      setError('');
    }
  }, [open]);

  const cloud = destinations.filter((d) => d.id !== '-1' && ['gdrive', 'dropbox', 'onedrive', 'softaws'].includes(d.type || ''));
  const clone = useMutation({
    mutationFn: () =>
      api.createCommand(serverId, {
        type: 'clone_destination',
        destination_id: sourceId,
        name: name.trim(),
        backup_location: path.trim(),
        disk_limit_percent: limit.trim(),
      }),
    onSuccess: () => {
      toast.success(`Cloning Backuply connection into "${name.trim()}" — the agent will create it in Backuply and report back on the Commands tab.`);
      void qc.invalidateQueries({ queryKey: ['commands'] });
      onOpenChange(false);
    },
    onError: (e) => setError(e instanceof ApiError ? e.message : 'Could not queue the clone command'),
  });

  const create = useMutation({
    mutationFn: () =>
      api.createCommand(serverId, {
        type: 'add_destination',
        destination:
          type === 'softaws'
            ? {
                name: name.trim(),
                type,
                backup_location: path.trim(),
                disk_limit_percent: limit.trim(),
                aws_endpoint: awsEndpoint.trim(),
                aws_region: awsRegion.trim(),
                aws_bucketname: awsBucket.trim(),
                aws_accessKey: awsKey.trim(),
                aws_secretKey: awsSecret,
              }
            : {
                name: name.trim(),
                type,
                hostname: hostname.trim(),
                port: port.trim(),
                username: username.trim(),
                ...(authMode === 'key' ? { ssh_key: sshKey, ssh_key_pass: sshKeyPass } : { password }),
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
    if (sourceId !== 'new') {
      if (!path.trim().startsWith('/')) return setError('Backup location must be absolute (start with /)');
      const n2 = Number(limit);
      if (!/^\d+$/.test(limit.trim()) || n2 < 1 || n2 > 100) return setError('Disk limit must be 1-100');
      clone.mutate();
      return;
    }
    if (type === 'softaws') {
      if (!awsRegion.trim() || !awsBucket.trim() || !awsKey.trim() || !awsSecret) return setError('Region, bucket, access key and secret key are required for S3');
    } else {
      if (!hostname.trim()) return setError('Hostname is required');
      if (!/^\d+$/.test(port.trim()) || Number(port) < 1 || Number(port) > 65535) return setError('Port must be 1-65535');
      if (!username.trim()) return setError('Username is required');
      if (authMode === 'key') {
        if (!sshKey.trim()) return setError('Private key is required');
        if (type === 'ftp' && !password) return setError('FTP requires a password');
      } else if (!password) return setError('Password is required');
    }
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
          {cloud.length > 0 && (
            <div>
              <Label htmlFor="dest-source">Source connection</Label>
              <Select id="dest-source" value={sourceId} onChange={(e) => setSourceId(e.target.value)}>
                <option value="new">New connection (FTP / SFTP / SSH / S3)</option>
                {cloud.map((d) => (
                  <option key={d.id} value={d.id}>Reuse Backuply connection: {d.name} ({d.type})</option>
                ))}
              </Select>
              <p className="mt-1 text-[11px] text-muted-foreground">
                Reusing a cloud connection takes its stored token from Backuply itself — no OAuth needed and credentials never leave the server.
              </p>
            </div>
          )}
          {sourceId !== 'new' && (
            <Notice tone="info">
              Creates a new Backuply destination with the same Google Drive / Dropbox / OneDrive connection as the selected one; only the name, folder path and disk limit change.
            </Notice>
          )}
          <div>
            <Label htmlFor="dest-name">Name</Label>
            <Input id="dest-name" value={name} onChange={(e) => setName(e.target.value)} placeholder="Backup FTP" />
          </div>
          {sourceId === 'new' && (
          <>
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
                <option value="softaws">Amazon S3 / S3 compatible</option>
              </Select>
            </div>
          </div>
          {type === 'softaws' ? (
            <div className="space-y-3">
              <div className="grid gap-3 sm:grid-cols-2">
                <div>
                  <Label htmlFor="dest-region">AWS region</Label>
                  <Input id="dest-region" value={awsRegion} onChange={(e) => setAwsRegion(e.target.value)} placeholder="us-east-1" />
                </div>
                <div>
                  <Label htmlFor="dest-bucket">Bucket name</Label>
                  <Input id="dest-bucket" value={awsBucket} onChange={(e) => setAwsBucket(e.target.value)} />
                </div>
              </div>
              <div>
                <Label htmlFor="dest-endpoint">Custom endpoint (optional)</Label>
                <Input id="dest-endpoint" value={awsEndpoint} onChange={(e) => setAwsEndpoint(e.target.value)} placeholder="https://s3.example.com" />
              </div>
              <div className="grid gap-3 sm:grid-cols-2">
                <div>
                  <Label htmlFor="dest-akey">Access key</Label>
                  <Input id="dest-akey" value={awsKey} onChange={(e) => setAwsKey(e.target.value)} autoComplete="off" />
                </div>
                <div>
                  <Label htmlFor="dest-asecret">Secret key</Label>
                  <Input id="dest-asecret" type="password" value={awsSecret} onChange={(e) => setAwsSecret(e.target.value)} autoComplete="new-password" />
                </div>
              </div>
            </div>
          ) : (
            <>
              <div className="grid gap-3 sm:grid-cols-2">
                <div>
                  <Label htmlFor="dest-host">Hostname</Label>
                  <Input id="dest-host" value={hostname} onChange={(e) => setHostname(e.target.value)} placeholder="backup.example.com" />
                </div>
                <div>
                  <Label htmlFor="dest-port">Port</Label>
                  <Input id="dest-port" value={port} onChange={(e) => setPort(e.target.value)} />
                </div>
              </div>
              <div>
                <Label htmlFor="dest-user">Username</Label>
                <Input id="dest-user" value={username} onChange={(e) => setUsername(e.target.value)} autoComplete="off" />
              </div>
              {type !== 'ftp' && (
                <div>
                  <Label htmlFor="dest-auth">Authentication</Label>
                  <Select id="dest-auth" value={authMode} onChange={(e) => setAuthMode(e.target.value as 'password' | 'key')}>
                    <option value="password">Password</option>
                    <option value="key">SSH private key</option>
                  </Select>
                </div>
              )}
              {authMode === 'key' && type !== 'ftp' ? (
                <div className="space-y-3">
                  <div>
                    <Label htmlFor="dest-key">Private key (PEM/OpenSSH, write-only)</Label>
                    <textarea
                      id="dest-key"
                      className="min-h-[84px] w-full rounded-md border border-border bg-background p-2 font-mono text-xs"
                      value={sshKey}
                      onChange={(e) => setSshKey(e.target.value)}
                      autoComplete="off"
                    />
                  </div>
                  <div>
                    <Label htmlFor="dest-keypass">Key passphrase (optional)</Label>
                    <Input id="dest-keypass" type="password" value={sshKeyPass} onChange={(e) => setSshKeyPass(e.target.value)} autoComplete="new-password" />
                  </div>
                </div>
              ) : (
                <div>
                  <Label htmlFor="dest-pass">Password</Label>
                  <Input id="dest-pass" type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="new-password" />
                </div>
              )}
            </>
          )}
          </>
          )}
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
            <Button onClick={submit} disabled={create.isPending || clone.isPending}>
              {create.isPending || clone.isPending ? 'Queuing…' : sourceId !== 'new' ? 'Clone backup server' : 'Add backup server'}
            </Button>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}
