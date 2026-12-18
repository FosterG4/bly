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
const CLOUD_LABEL: Record<string, string> = { gdrive: 'Google Drive', dropbox: 'Dropbox', onedrive: 'OneDrive' };
const isCloudType = (t: string) => t in CLOUD_LABEL;

const PROTOCOL_HELP: Record<string, { title: string; steps: string[] }> = {
  ftp: {
    title: 'FTP backup server',
    steps: [
      'Enter the FTP server hostname (or IP) and port — usually 21.',
      'Enter the FTP username and its password.',
      'Set the folder where archives will be stored (must exist and be writable).',
      'Click Add backup server. The connection is checked by Backuply before saving; credentials are stored write-only.',
    ],
  },
  sftp: {
    title: 'SFTP backup server',
    steps: [
      'Enter the SSH/SFTP hostname (or IP) and port — usually 22.',
      'Enter the SSH username. Authentication: Password or SSH private key.',
      'For a key, paste the PEM/OpenSSH private key (write-only) and its passphrase if it has one.',
      'Set the remote folder for archives, then click Add backup server.',
    ],
  },
  ssh: {
    title: 'SSH (SFTP) backup server',
    steps: [
      'Uses SSH for transport with Backuply\'s SSH/SFTP handler. Enter the host and SSH port (22).',
      'Enter the SSH username, then choose Password or SSH private key (paste key PEM/OpenSSH + optional passphrase).',
      'The SSH account must be allowed to log in and write to the backup folder.',
      'Set the remote folder, then click Add backup server — Backuply verifies the connection.',
    ],
  },
  softaws: {
    title: 'Amazon S3 / S3-compatible backup server',
    steps: [
      'Enter the AWS region (e.g. us-east-1) and the exact existing bucket name.',
      'For non-AWS storage (MinIO, Wasabi, Cloudflare R2, Backblaze B2, etc.) set Custom endpoint to its S3 URL; leave empty for AWS.',
      'Enter the access key and secret key with read/write access to the bucket (stored write-only).',
      'Set the folder prefix for archives, then click Add S3 backup server.',
    ],
  },
  gdrive: {
    title: 'Google Drive — connect with OAuth',
    steps: [
      'Enter a name, the backup folder path (e.g. /backup) and disk limit, then click Connect Google Drive.',
      'Approve Backuply access in the Google tab that opens (it may ask you to sign in).',
      'Google returns to your server; if the browser shows a WHM 401 / "Token Keamanan Tidak Valid" page, that is expected — copy the FULL URL from that address bar.',
      'Paste that URL into "Callback URL (or authorization code)" and click Finish connection. The destination appears automatically once Backuply confirms it.',
    ],
  },
  dropbox: {
    title: 'Dropbox — authorize with a one-time code',
    steps: [
      'Enter a name, the backup folder path and disk limit, then click Connect Dropbox.',
      'Click Open Dropbox authorize page, sign in and approve Backuply access.',
      'Copy the authorization code Dropbox displays (if a page shows a code, copy it exactly).',
      'Paste the code into the Dropbox authorization code box and click Complete Dropbox connection.',
    ],
  },
  onedrive: {
    title: 'OneDrive — connect with Microsoft OAuth',
    steps: [
      'Enter a name, the backup folder path (e.g. /backup) and disk limit, then click Connect OneDrive.',
      'Sign in to Microsoft and approve Backuply access in the tab that opens.',
      'Microsoft returns to your server; if the browser shows a WHM 401 / "Token Keamanan Tidak Valid" page, that is expected — copy the FULL URL from that address bar.',
      'Paste that URL into "Callback URL (or authorization code)" and click Finish connection. The destination appears automatically once Backuply confirms it.',
    ],
  },
};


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
  const [oauthUrl, setOauthUrl] = React.useState('');
  const [oauthBusy, setOauthBusy] = React.useState(false);
  const [dropboxUrl, setDropboxUrl] = React.useState('');
  const [authCode, setAuthCode] = React.useState('');
  const [callbackText, setCallbackText] = React.useState('');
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
      setOauthUrl('');
      setOauthBusy(false);
      setDropboxUrl('');
      setAuthCode('');
      setCallbackText('');
      setError('');
    }
  }, [open]);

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

  const startOAuth = async (code = '') => {
    setError('');
    setOauthBusy(true);
    try {
      const res = await api.createCommand(serverId, {
        type: 'oauth_start',
        provider: type,
        name: name.trim(),
        backup_location: path.trim(),
        disk_limit_percent: limit.trim(),
        ...(code ? { auth_code: code } : {}),
      });
      const id = res.command.id;
      let output = '';
      for (let i = 0; i < 40; i++) {
        const list = await api.commands(serverId);
        const c = list.commands.find((x) => x.id === id);
        if (c && ['succeeded', 'failed', 'rejected', 'cancelled', 'expired'].includes(c.status)) {
          if (c.status === 'succeeded') {
            output = c.output.trim();
          } else {
            throw new Error(c.error || `OAuth start ${c.status}`);
          }
          break;
        }
        await new Promise((r) => setTimeout(r, 2500));
      }
      if (!output) throw new Error('Timed out waiting for the agent to start OAuth');
      if (output.startsWith('authorize:')) {
        setDropboxUrl(output.slice('authorize:'.length));
        setError('');
      } else if (output.startsWith('https://')) {
        setOauthUrl(output);
      } else {
        toast.success(`Backup server connected: ${name.trim()}`);
        void qc.invalidateQueries({ queryKey: ['server', serverId] });
        onOpenChange(false);
      }
    } catch (e) {
      setError(e instanceof ApiError ? e.message : e instanceof Error ? e.message : 'Could not start the cloud connection');
    } finally {
      setOauthBusy(false);
    }
  };

  const destinationReady = async (): Promise<boolean> => {
    try {
      const res = await api.server(serverId);
      return (res.server?.destinations ?? []).some((d) => d.name === name.trim());
    } catch {
      return false;
    }
  };

  React.useEffect(() => {
    if (!open || !oauthUrl) return;
    let stopped = false;
    const check = async () => {
      if (stopped) return;
      if (await destinationReady()) {
        if (stopped) return;
        toast.success(`Backup server connected: ${name.trim()}`);
        void qc.invalidateQueries({ queryKey: ['server', serverId] });
        setOauthUrl('');
        onOpenChange(false);
      }
    };
    const iv = window.setInterval(() => void check(), 4000);
    return () => {
      stopped = true;
      window.clearInterval(iv);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, oauthUrl, name, serverId]);

  const submit = () => {
    setError('');
    if (isCloudType(type)) {
      if (!/^[A-Za-z0-9][A-Za-z0-9 _.-]{0,99}$/.test(name.trim())) return setError('Name is required (letters, digits, spaces, . _ -)');
      if (!path.trim().startsWith('/')) return setError('Path must be absolute (start with /)');
      const cn = Number(limit);
      if (!/^\d+$/.test(limit.trim()) || cn < 1 || cn > 100) return setError('Disk limit must be 1-100');
      void startOAuth();
      return;
    }
    if (!/^[A-Za-z0-9][A-Za-z0-9 _.-]{0,99}$/.test(name.trim())) return setError('Name is required (letters, digits, spaces, . _ -)');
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
          {oauthUrl && (
            <div className="space-y-3">
              <Notice tone="warn">
                <strong>Security note:</strong> this one-time link contains a short-lived WHM panel session for {serverName} (Backuply&apos;s broker redirects back through it). Open it only on a device you trust; the session is minted just for this connection and expires on its own.
              </Notice>
              <div>
                <a
                  href={oauthUrl}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="inline-flex items-center gap-2 rounded-[6px] bg-primary px-3 py-2 text-sm font-medium text-primary-foreground hover:opacity-90"
                >
                  Open {CLOUD_LABEL[type] ?? type} consent page ↗
                </a>
              </div>
              <p className="text-xs text-muted-foreground">
                Approve access in the new tab, then come back here — we check every few seconds and close this dialog when Backuply creates the destination (name <span className="font-mono">{name.trim()}</span>, folder <span className="font-mono">{path.trim()}</span>).
              </p>
              <div className="space-y-2 rounded-[6px] border border-border p-3">
                <p className="text-xs text-muted-foreground">
                  <strong>Browser shows a WHM error (401 / &quot;Token Keamanan Tidak Valid&quot;) after approving?</strong> That is expected: Backuply redirects back through a one-time server session that only the agent holds. Copy the <strong>full URL</strong> from that error page&apos;s address bar, paste it below, and click Finish connection.
                </p>
                <div>
                  <Label htmlFor="dest-callback-input">Callback URL (or authorization code)</Label>
                  <Input
                    id="dest-callback-input"
                    value={callbackText}
                    onChange={(e) => setCallbackText(e.target.value)}
                    placeholder="https://…/cgi/backuply/index.php?act=add_backup_server&…_auth_code=…"
                    autoComplete="off"
                  />
                </div>
                <div className="flex justify-end">
                  <Button
                    onClick={() => {
                      const txt = callbackText.trim();
                      let code = txt;
                      if (txt.includes('://')) {
                        try {
                          const u = new URL(txt);
                          code = u.searchParams.get(`${type}_auth_code`) || u.searchParams.get('code') || '';
                        } catch {
                          code = '';
                        }
                      }
                      if (!code) return setError('Copy the full URL from the browser address bar after approving (it must contain the auth code).');
                      void startOAuth(code);
                    }}
                    disabled={oauthBusy}
                  >
                    {oauthBusy ? 'Connecting…' : 'Finish connection'}
                  </Button>
                </div>
              </div>
              <div className="flex justify-end gap-2">
                <Button variant="outline" onClick={() => { setOauthUrl(''); onOpenChange(false); }}>Cancel</Button>
                <Button
                  onClick={async () => {
                    if (await destinationReady()) {
                      toast.success(`Backup server connected: ${name.trim()}`);
                      void qc.invalidateQueries({ queryKey: ['server', serverId] });
                      setOauthUrl('');
                      onOpenChange(false);
                    } else {
                      toast.info('Not connected yet — approve access in the consent tab first.');
                    }
                  }}
                >
                  I&apos;ve approved — check now
                </Button>
              </div>
            </div>
          )}
          {dropboxUrl && !oauthUrl && (
            <div className="space-y-3">
              <Notice tone="warn">
                Backuply needs a one-time <strong>Dropbox authorization code</strong>. Open the Dropbox page, approve access for Backuply, copy the code it shows, and paste it here to finish connecting (name <span className="font-mono">{name.trim()}</span>, folder <span className="font-mono">{path.trim()}</span>).
              </Notice>
              <div>
                <a
                  href={dropboxUrl}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="inline-flex items-center gap-2 rounded-[6px] bg-primary px-3 py-2 text-sm font-medium text-primary-foreground hover:opacity-90"
                >
                  Open Dropbox authorize page ↗
                </a>
              </div>
              <div>
                <Label htmlFor="dest-dropbox-code">Dropbox authorization code</Label>
                <Input
                  id="dest-dropbox-code"
                  value={authCode}
                  onChange={(e) => setAuthCode(e.target.value)}
                  placeholder="Paste the code Dropbox shows after you approve"
                  autoComplete="off"
                />
              </div>
              <div className="flex justify-end gap-2">
                <Button variant="outline" onClick={() => { setDropboxUrl(''); onOpenChange(false); }}>Cancel</Button>
                <Button
                  onClick={() => {
                    if (!authCode.trim()) return setError('Paste the Dropbox authorization code');
                    void startOAuth(authCode.trim());
                  }}
                  disabled={oauthBusy}
                >
                  {oauthBusy ? 'Connecting…' : 'Complete Dropbox connection'}
                </Button>
              </div>
            </div>
          )}
          {!oauthUrl && !dropboxUrl && (
            <>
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
                <option value="softaws">Amazon S3 / S3 compatible</option>
                <option value="gdrive">Google Drive (connect via Backuply OAuth)</option>
                <option value="dropbox">Dropbox (connect via Backuply OAuth)</option>
                <option value="onedrive">OneDrive (connect via Backuply OAuth)</option>
              </Select>
            </div>
          </div>
          <div className="rounded-[6px] border border-border bg-muted/40 p-3 text-xs" data-testid="protocol-help">
            <p className="font-medium text-foreground">{PROTOCOL_HELP[type]?.title}</p>
            <ol className="mt-1 list-decimal space-y-1 pl-4 text-muted-foreground">
              {(PROTOCOL_HELP[type]?.steps ?? []).map((step, i) => (
                <li key={i}>{step}</li>
              ))}
            </ol>
          </div>
          {isCloudType(type) ? null : type === 'softaws' ? (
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
            <Button onClick={submit} disabled={create.isPending || oauthBusy}>
              {oauthBusy ? 'Starting OAuth…' : isCloudType(type) ? `Connect ${CLOUD_LABEL[type]}` : create.isPending ? 'Queuing…' : type === 'softaws' ? 'Add S3 backup server' : 'Add backup server'}
            </Button>
          </div>
            </>
          )}
        </div>
      </DialogContent>
    </Dialog>
  );
}
