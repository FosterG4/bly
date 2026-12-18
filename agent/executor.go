package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/gbackup/gbackup/adapter/backuply"
	"github.com/gbackup/gbackup/proto"
)

// restartableServices is the allowlist for restart_service on the agent.
var restartableServices = map[string]bool{
	"httpd": true, "apache2": true, "nginx": true, "lsws": true,
	"mysqld": true, "mariadb": true, "postgresql": true,
	"dovecot": true, "exim": true, "postfix": true,
	"crond": true, "cron": true, "named": true, "pure-ftpd": true, "proftpd": true,
}

// Executor runs verified commands through the Backuply adapter.
type Executor struct {
	adapter  backuply.Adapter
	serverID string
	client   *HubClient
}

func (e *Executor) Execute(ctx context.Context, cmd proto.SignedCommand) proto.CommandResultRequest {
	started := time.Now().UTC()
	res := proto.CommandResultRequest{StartedAt: started, Status: "failed"}
	var args map[string]any
	if len(cmd.Args) > 0 {
		if err := json.Unmarshal(cmd.Args, &args); err != nil {
			res.Error = "invalid command args: " + err.Error()
			res.FinishedAt = time.Now().UTC()
			return res
		}
	}
	if args == nil {
		args = map[string]any{}
	}

	var output string
	var err error
	switch cmd.Type {
	case proto.CmdCollectState:
		rep, rerr := e.adapter.CollectState(ctx)
		res.FinishedAt = time.Now().UTC()
		if rerr != nil {
			res.Error = rerr.Error()
			return res
		}
		res.Status = "succeeded"
		res.Output = "state collected"
		res.Report = &rep
		return res

	case proto.CmdBackupNow:
		user := fmt.Sprint(args["user"])
		if user == "" || user == "<nil>" {
			res.Error = "user is required"
			res.FinishedAt = time.Now().UTC()
			return res
		}
		output, err = e.adapter.BackupNow(ctx, user)
		res.Output = truncate(output, 16<<10)
		res.FinishedAt = time.Now().UTC()
		if err != nil {
			res.Error = err.Error()
			return res
		}
		res.Status = "succeeded"
		res.Run = &proto.RunReport{
			Kind: "backup_now", UserName: user, Status: "completed",
			StartedAt: started, FinishedAt: res.FinishedAt,
			Message: truncate(output, 1000),
			Details: map[string]any{"backup_type": "full"},
		}
		return res

	case proto.CmdRestartService:
		svc := fmt.Sprint(args["service"])
		if !restartableServices[svc] {
			res.Error = "service is not on the restart allowlist"
			res.FinishedAt = time.Now().UTC()
			return res
		}
		rctx, rcancel := context.WithTimeout(ctx, 60*time.Second)
		cmdOut, rerr := exec.CommandContext(rctx, "systemctl", "restart", svc).CombinedOutput()
		rcancel()
		res.Output = truncate("systemctl restart "+svc+"\n"+string(cmdOut), 8<<10)
		res.FinishedAt = time.Now().UTC()
		if rerr != nil {
			res.Error = "systemctl restart " + svc + ": " + rerr.Error()
			return res
		}
		res.Status = "succeeded"
		res.Run = &proto.RunReport{
			Kind: "restart_service", JobName: svc, Status: "completed",
			StartedAt: started, FinishedAt: res.FinishedAt,
			Message: truncate(string(cmdOut), 500),
		}
		return res

	case proto.CmdServiceLogs:
		svc := fmt.Sprint(args["service"])
		if !restartableServices[svc] {
			res.Error = "service is not on the service allowlist"
			res.FinishedAt = time.Now().UTC()
			return res
		}
		lctx, lcancel := context.WithTimeout(ctx, 20*time.Second)
		cmdOut, lerr := exec.CommandContext(lctx, "journalctl", "-u", svc, "-n", "50", "--no-pager", "--no-hostname").CombinedOutput()
		lcancel()
		res.Output = truncate("journalctl -u "+svc+" -n 50\n"+string(cmdOut), 16<<10)
		res.FinishedAt = time.Now().UTC()
		if lerr != nil {
			res.Error = "journalctl -u " + svc + ": " + lerr.Error()
			return res
		}
		res.Status = "succeeded"
		return res

	case proto.CmdRunJob:
		job := fmt.Sprint(args["job_name"])
		if job == "" || job == "<nil>" {
			res.Error = "job_name is required"
			res.FinishedAt = time.Now().UTC()
			return res
		}
		output, err = e.adapter.RunJob(ctx, job)
		res.Output = truncate(output, 16<<10)
		res.FinishedAt = time.Now().UTC()
		if err != nil {
			res.Error = err.Error()
			return res
		}
		res.Status = "succeeded"
		return res

	case proto.CmdOAuthStart:
		provider := fmt.Sprint(args["provider"])
		name := fmt.Sprint(args["name"])
		loc := fmt.Sprint(args["backup_location"])
		lim := fmt.Sprint(args["disk_limit_percent"])
		if lim == "<nil>" {
			lim = ""
		}
		code := fmt.Sprint(args["auth_code"])
		if code == "<nil>" {
			code = ""
		}
		out, oerr := e.adapter.StartOAuth(ctx, provider, name, loc, lim, code)
		res.FinishedAt = time.Now().UTC()
		if oerr != nil {
			res.Error = oerr.Error()
			return res
		}
		res.Status = "succeeded"
		res.Output = out
		return res

	case proto.CmdAddDestination:
		spec, _ := args["destination"].(map[string]any)
		if spec == nil {
			res.Error = "destination is required"
			res.FinishedAt = time.Now().UTC()
			return res
		}
		out, aerr := e.adapter.AddDestination(ctx, spec)
		res.FinishedAt = time.Now().UTC()
		if aerr != nil {
			res.Error = aerr.Error()
			return res
		}
		res.Status = "succeeded"
		res.Output = out
		return res

	case proto.CmdTestDestination:
		dest := fmt.Sprint(args["destination_id"])
		if dest == "" || dest == "<nil>" {
			res.Error = "destination_id is required"
			res.FinishedAt = time.Now().UTC()
			return res
		}
		out, terr := e.adapter.TestDestination(ctx, dest)
		res.FinishedAt = time.Now().UTC()
		if terr != nil {
			res.Error = terr.Error()
			return res
		}
		res.Status = "succeeded"
		res.Output = out
		return res

	case proto.CmdDeleteDestination:
		dest := fmt.Sprint(args["destination_id"])
		if dest == "" || dest == "<nil>" {
			res.Error = "destination_id is required"
			res.FinishedAt = time.Now().UTC()
			return res
		}
		out, derr := e.adapter.DeleteDestination(ctx, dest)
		res.FinishedAt = time.Now().UTC()
		if derr != nil {
			res.Error = derr.Error()
			return res
		}
		res.Status = "succeeded"
		res.Output = out
		return res

	case proto.CmdDownloadBackup:
		user := fmt.Sprint(args["user"])
		fn := fmt.Sprint(args["filename"])
		sid := fmt.Sprint(args["server_id"])
		if sid == "" || sid == "<nil>" {
			sid = "-1"
		}
		if user == "" || user == "<nil>" || fn == "" || fn == "<nil>" {
			res.Error = "user and filename are required"
			res.FinishedAt = time.Now().UTC()
			return res
		}
		path, derr := e.adapter.DownloadBackup(ctx, user, fn, sid)
		if derr != nil {
			res.Error = derr.Error()
			res.FinishedAt = time.Now().UTC()
			return res
		}
		defer os.Remove(path)
		st, serr := os.Stat(path)
		if serr != nil {
			res.Error = "downloaded file missing: " + serr.Error()
			res.FinishedAt = time.Now().UTC()
			return res
		}
		if e.client == nil {
			res.Error = "hub client unavailable for upload"
			res.FinishedAt = time.Now().UTC()
			return res
		}
		uctx, ucancel := context.WithTimeout(ctx, 30*time.Minute)
		uerr := e.client.UploadDownload(uctx, cmd.ID, fn, path)
		ucancel()
		res.FinishedAt = time.Now().UTC()
		if uerr != nil {
			res.Error = "upload to hub failed: " + uerr.Error()
			return res
		}
		res.Status = "succeeded"
		res.Output = fmt.Sprintf("downloaded %s (%d bytes) and uploaded it to the hub", fn, st.Size())
		return res

	case proto.CmdEnableJob, proto.CmdDisableJob:
		job := fmt.Sprint(args["job_name"])
		if job == "" || job == "<nil>" {
			res.Error = "job_name is required"
			res.FinishedAt = time.Now().UTC()
			return res
		}
		output, err = e.adapter.SetJobEnabled(ctx, job, cmd.Type == proto.CmdEnableJob)
		res.Output = truncate(output, 16<<10)
		res.FinishedAt = time.Now().UTC()
		if err != nil {
			res.Error = err.Error()
			return res
		}
		res.Status = "succeeded"
		return res

	case proto.CmdSaveJob:
		spec, _ := args["spec"].(map[string]any)
		if spec == nil {
			res.Error = "spec is required"
			res.FinishedAt = time.Now().UTC()
			return res
		}
		if _, ok := spec["job_name"]; !ok && args["job_name"] != nil {
			spec["job_name"] = args["job_name"]
		}
		output, err = e.adapter.ApplyJob(ctx, spec)
		res.Output = truncate(output, 16<<10)
		res.FinishedAt = time.Now().UTC()
		if err != nil {
			res.Error = err.Error()
			return res
		}
		res.Status = "succeeded"
		return res

	case proto.CmdApplyTemplate:
		spec, _ := args["spec"].(map[string]any)
		if spec == nil {
			spec = map[string]any{}
		}
		if _, ok := spec["job_name"]; !ok && args["job_name"] != nil {
			spec["job_name"] = args["job_name"]
		}
		output, err = e.adapter.ApplyJob(ctx, spec)
		res.Output = truncate(output, 16<<10)
		res.FinishedAt = time.Now().UTC()
		if err != nil {
			res.Error = err.Error()
			return res
		}
		res.Status = "succeeded"
		return res

	case proto.CmdDeleteJob:
		job := fmt.Sprint(args["job_name"])
		if job == "" || job == "<nil>" {
			res.Error = "job_name is required"
			res.FinishedAt = time.Now().UTC()
			return res
		}
		output, err = e.adapter.DeleteJob(ctx, job)
		res.Output = truncate(output, 16<<10)
		res.FinishedAt = time.Now().UTC()
		if err != nil {
			res.Error = err.Error()
			return res
		}
		res.Status = "succeeded"
		return res

	case proto.CmdRefreshLicense:
		output, err = e.adapter.RefreshLicense(ctx)
		res.Output = truncate(output, 16<<10)
		res.FinishedAt = time.Now().UTC()
		if err != nil {
			res.Error = err.Error()
			return res
		}
		res.Status = "succeeded"
		return res

	case proto.CmdUpdate:
		output, err = e.adapter.Update(ctx)
		res.Output = truncate(output, 16<<10)
		res.FinishedAt = time.Now().UTC()
		if err != nil {
			res.Error = err.Error()
			return res
		}
		res.Status = "succeeded"
		return res

	case proto.CmdSettingsUpdate:
		email := fmt.Sprint(args["soft_email"])
		path := fmt.Sprint(args["backup_data_path"])
		if path == "<nil>" {
			path = ""
		}
		if err := e.adapter.UpdateSettings(ctx, email, path); err != nil {
			res.Error = err.Error()
			res.FinishedAt = time.Now().UTC()
			return res
		}
		res.Status = "succeeded"
		res.Output = "settings updated"
		res.FinishedAt = time.Now().UTC()
		return res

	case proto.CmdRestoreCheck:
		user := fmt.Sprint(args["user"])
		if user == "" || user == "<nil>" {
			res.Error = "user is required"
			res.FinishedAt = time.Now().UTC()
			return res
		}
		filename := ""
		if v, ok := args["filename"]; ok && v != nil {
			filename = fmt.Sprint(v)
		}
		check, err := e.adapter.CheckRestore(ctx, user, filename)
		res.FinishedAt = time.Now().UTC()
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
				res.Status = "failed"
				res.Error = "restore_check timed out (not verified)"
				return res
			}
			res.Error = err.Error()
			return res
		}
		res.Output = truncate(check.Message, 4<<10)
		status := "failed"
		runStatus := "failed"
		switch {
		case check.OK:
			status = "succeeded"
			runStatus = "succeeded"
		case check.Unsupported:
			runStatus = "unsupported"
		case check.TimedOut:
			runStatus = "unverified"
		}
		res.Status = status
		if !check.OK {
			res.Error = check.Message
		}
		details := map[string]any{
			"filename": check.Filename, "archive_listed": check.Archive,
			"entries": check.Entries, "metadata_valid": check.MetaOK,
			"unsupported": check.Unsupported, "timed_out": check.TimedOut,
		}
		res.Run = &proto.RunReport{
			Kind: "restore_check", UserName: user, JobName: check.Filename,
			Status: runStatus, StartedAt: started, FinishedAt: res.FinishedAt,
			Message: truncate(check.Message, 1000), Details: details,
		}
		return res

	case proto.CmdRestore:
		user := fmt.Sprint(args["user"])
		if user == "" || user == "<nil>" {
			res.Error = "user is required"
			res.FinishedAt = time.Now().UTC()
			return res
		}
		filename := ""
		if v, ok := args["filename"]; ok && v != nil {
			filename = fmt.Sprint(v)
		}
		rr, err := e.adapter.Restore(ctx, user, filename)
		res.FinishedAt = time.Now().UTC()
		res.Output = truncate(rr.Output, 16<<10)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
				res.Status = "failed"
				res.Error = "restore timed out (state unknown)"
			} else {
				res.Error = err.Error()
			}
			res.Run = &proto.RunReport{
				Kind: "restore", UserName: user, JobName: rr.Filename,
				Status: "failed", StartedAt: started, FinishedAt: res.FinishedAt,
				Message: truncate(res.Error, 1000),
				Details: map[string]any{"filename": rr.Filename},
			}
			return res
		}
		res.Status = "succeeded"
		res.Run = &proto.RunReport{
			Kind: "restore", UserName: user, JobName: rr.Filename,
			Status: "completed", StartedAt: started, FinishedAt: res.FinishedAt,
			Message: truncate(rr.Message, 1000),
			Details: map[string]any{"filename": rr.Filename, "backup_type": rr.BackupType},
		}
		return res

	default:
		res.Error = "unsupported command type"
		res.FinishedAt = time.Now().UTC()
		return res
	}
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return strings.ToValidUTF8(s[:max], "") + "\n[truncated]"
}

// isTransient reports whether an adapter error is worth retrying.
func isTransient(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, backuply.ErrUnsupported) || errors.Is(err, backuply.ErrNotConfigured) {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "timeout") || strings.Contains(msg, "connection")
}
