//go:build windows

package scheduler

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf16"

	ole "github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"

	"novasync/internal/store"
)

const TaskFolder = `\NovaSync`

const (
	taskCreateOrUpdate        = 6
	taskLogonInteractiveToken = 3
	taskEnumHidden            = 1

	hresultFileNotFound = 0x80070002
	hresultPathNotFound = 0x80070003
	sFalse              = 0x00000001
	rpcEChangedMode     = 0x80010106
)

var xmlWeekdayTag = map[string]string{
	"mon": "Monday",
	"tue": "Tuesday",
	"wed": "Wednesday",
	"thu": "Thursday",
	"fri": "Friday",
	"sat": "Saturday",
	"sun": "Sunday",
}

var taskStateNames = map[int]string{
	0: "Unknown",
	1: "Disabled",
	2: "Queued",
	3: "Ready",
	4: "Running",
}

// TaskStatus captures the live Windows Task Scheduler state for a job.
type TaskStatus struct {
	Exists         bool   `json:"exists"`
	Enabled        bool   `json:"enabled"`
	State          string `json:"state"`
	LastRunTime    string `json:"last_run_time"`
	NextRunTime    string `json:"next_run_time"`
	LastTaskResult int    `json:"last_task_result"`
}

// Manager creates, updates, queries, and deletes Windows Scheduled Tasks under \NovaSync\.
type Manager struct {
	CLIPath string
	DBPath  string
}

// NewManager creates a Windows Task Scheduler manager invoking cliPath.
func NewManager(cliPath, dbPath string) *Manager {
	return &Manager{CLIPath: cliPath, DBPath: dbPath}
}

// TaskName returns the full Task Scheduler path for a job ID.
func TaskName(jobID string) string {
	return TaskFolder + `\` + jobID
}

// SanitizeTaskLabel cleans a job name so it is safe as a Windows Task Scheduler task name prefix.
func SanitizeTaskLabel(name string) string {
	replacer := strings.NewReplacer(
		`\`, " ",
		`/`, " ",
		`:`, " ",
		`*`, " ",
		`?`, " ",
		`"`, " ",
		`<`, " ",
		`>`, " ",
		`|`, " ",
	)
	cleaned := strings.Join(strings.Fields(replacer.Replace(name)), " ")
	runes := []rune(cleaned)
	if len(runes) > 48 {
		cleaned = strings.TrimSpace(string(runes[:48]))
	}
	return cleaned
}

// TaskShortName returns "<SanitizedJobName> - <jobID>" (or just jobID if name is empty).
func TaskShortName(job store.Job) string {
	label := SanitizeTaskLabel(job.Name)
	if label == "" {
		return job.ID
	}
	return label + " - " + job.ID
}

func extractJobID(taskName string) string {
	if idx := strings.LastIndex(taskName, " - "); idx != -1 {
		id := strings.TrimSpace(taskName[idx+3:])
		if id != "" {
			return id
		}
	}
	return strings.TrimSpace(taskName)
}

func hasIntervalTrigger(sched Schedule) bool {
	for _, t := range sched.Triggers {
		if t.Kind == TriggerIntervalMinutes || t.Kind == TriggerIntervalHours {
			return true
		}
	}
	return false
}

func currentUserID() string {
	if u, err := user.Current(); err == nil && strings.TrimSpace(u.Username) != "" {
		return u.Username
	}
	dom := strings.TrimSpace(os.Getenv("USERDOMAIN"))
	usr := strings.TrimSpace(os.Getenv("USERNAME"))
	if dom != "" && usr != "" {
		return dom + `\` + usr
	}
	return usr
}

func xmlEscape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func buildTriggerXML(t Trigger, enabledStr, today, userID string) (string, error) {
	startTime := t.StartTime
	if startTime == "" {
		startTime = "00:00"
	}
	startBoundary := fmt.Sprintf("%sT%s:00", today, startTime)

	delayXML := ""
	if t.DelaySeconds > 0 {
		delayXML = fmt.Sprintf("\n      <Delay>PT%dS</Delay>", t.DelaySeconds)
	}

	switch t.Kind {
	case TriggerLogon:
		userXML := ""
		if strings.TrimSpace(userID) != "" {
			userXML = fmt.Sprintf("\n      <UserId>%s</UserId>", xmlEscape(userID))
		}
		return fmt.Sprintf(`    <LogonTrigger>
      <Enabled>%s</Enabled>%s%s
    </LogonTrigger>`, enabledStr, userXML, delayXML), nil

	case TriggerBoot:
		return fmt.Sprintf(`    <BootTrigger>
      <Enabled>%s</Enabled>%s
    </BootTrigger>`, enabledStr, delayXML), nil

	case TriggerIntervalMinutes:
		return fmt.Sprintf(`    <CalendarTrigger>
      <Repetition>
        <Interval>PT%dM</Interval>
        <Duration>P1D</Duration>
        <StopAtDurationEnd>false</StopAtDurationEnd>
      </Repetition>
      <StartBoundary>%s</StartBoundary>
      <Enabled>%s</Enabled>
      <ScheduleByDay>
        <DaysInterval>1</DaysInterval>
      </ScheduleByDay>
    </CalendarTrigger>`, t.Interval, startBoundary, enabledStr), nil

	case TriggerIntervalHours:
		return fmt.Sprintf(`    <CalendarTrigger>
      <Repetition>
        <Interval>PT%dH</Interval>
        <Duration>P1D</Duration>
        <StopAtDurationEnd>false</StopAtDurationEnd>
      </Repetition>
      <StartBoundary>%s</StartBoundary>
      <Enabled>%s</Enabled>
      <ScheduleByDay>
        <DaysInterval>1</DaysInterval>
      </ScheduleByDay>
    </CalendarTrigger>`, t.Interval, startBoundary, enabledStr), nil

	case TriggerDaily:
		return fmt.Sprintf(`    <CalendarTrigger>
      <StartBoundary>%s</StartBoundary>
      <Enabled>%s</Enabled>
      <ScheduleByDay>
        <DaysInterval>1</DaysInterval>
      </ScheduleByDay>
    </CalendarTrigger>`, startBoundary, enabledStr), nil

	case TriggerWeekly:
		var dayTags []string
		for _, d := range t.DaysOfWeek {
			if tag, ok := xmlWeekdayTag[d]; ok {
				dayTags = append(dayTags, fmt.Sprintf("          <%s />", tag))
			}
		}
		if len(dayTags) == 0 {
			return "", fmt.Errorf("weekly trigger has no valid weekdays")
		}
		return fmt.Sprintf(`    <CalendarTrigger>
      <StartBoundary>%s</StartBoundary>
      <Enabled>%s</Enabled>
      <ScheduleByWeek>
        <DaysOfWeek>
%s
        </DaysOfWeek>
        <WeeksInterval>1</WeeksInterval>
      </ScheduleByWeek>
    </CalendarTrigger>`, startBoundary, enabledStr, strings.Join(dayTags, "\n")), nil

	default:
		return "", fmt.Errorf("unsupported trigger kind %q", t.Kind)
	}
}

func buildTaskXMLString(job store.Job, sched Schedule, cliExePath, dbPath string) (string, error) {
	if strings.TrimSpace(job.ID) == "" {
		return "", fmt.Errorf("job ID is required")
	}
	if strings.TrimSpace(cliExePath) == "" {
		return "", fmt.Errorf("cli executable path is required")
	}
	if err := sched.Validate(); err != nil {
		return "", err
	}
	if sched.IsManual() {
		return "", fmt.Errorf("cannot build task XML for manual/empty schedule")
	}

	today := time.Now().Format("2006-01-02")
	enabledStr := "true"
	if !job.Enabled {
		enabledStr = "false"
	}
	userID := currentUserID()

	var triggerBlocks []string
	for _, t := range sched.Triggers {
		block, err := buildTriggerXML(t, enabledStr, today, userID)
		if err != nil {
			return "", err
		}
		triggerBlocks = append(triggerBlocks, block)
	}

	args := fmt.Sprintf("run --job %s --trigger scheduled", job.ID)
	if strings.TrimSpace(dbPath) != "" {
		args = fmt.Sprintf(`--db "%s" %s`, dbPath, args)
	}

	startWhenAvailable := "true"
	if hasIntervalTrigger(sched) {
		startWhenAvailable = "false"
	}

	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>%s</Description>
  </RegistrationInfo>
  <Triggers>
%s
  </Triggers>
  <Principals>
    <Principal id="Author">
      <LogonType>InteractiveToken</LogonType>
      <RunLevel>LeastPrivilege</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <AllowHardTerminate>true</AllowHardTerminate>
    <StartWhenAvailable>%s</StartWhenAvailable>
    <RunOnlyIfNetworkAvailable>false</RunOnlyIfNetworkAvailable>
    <AllowStartOnDemand>true</AllowStartOnDemand>
    <Enabled>%s</Enabled>
    <Hidden>false</Hidden>
    <RunOnlyIfIdle>false</RunOnlyIfIdle>
    <WakeToRun>false</WakeToRun>
    <ExecutionTimeLimit>PT12H</ExecutionTimeLimit>
    <Priority>7</Priority>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>%s</Command>
      <Arguments>%s</Arguments>
      <WorkingDirectory>%s</WorkingDirectory>
    </Exec>
  </Actions>
</Task>
`, xmlEscape("NovaSync scheduled sync job: "+job.Name),
		strings.Join(triggerBlocks, "\n"),
		startWhenAvailable,
		enabledStr,
		xmlEscape(cliExePath),
		xmlEscape(args),
		xmlEscape(filepath.Dir(cliExePath)),
	), nil
}

// BuildTaskXML generates a Task Scheduler 1.2 XML definition encoded as UTF-16LE with BOM.
func BuildTaskXML(job store.Job, sched Schedule, cliExePath, dbPath string) ([]byte, error) {
	xmlDoc, err := buildTaskXMLString(job, sched, cliExePath, dbPath)
	if err != nil {
		return nil, err
	}
	return encodeUTF16LEWithBOM(xmlDoc), nil
}

func encodeUTF16LEWithBOM(s string) []byte {
	runes := utf16.Encode([]rune(s))
	out := make([]byte, 2+len(runes)*2)
	out[0] = 0xFF
	out[1] = 0xFE
	for i, r := range runes {
		out[2+i*2] = byte(r)
		out[2+i*2+1] = byte(r >> 8)
	}
	return out
}

func isCOMNotFound(err error) bool {
	if err == nil {
		return false
	}
	var oleErr *ole.OleError
	if errors.As(err, &oleErr) {
		code := uint32(oleErr.Code())
		if code == hresultFileNotFound || code == hresultPathNotFound {
			return true
		}
		if oleErr.SubError() != nil {
			var ex ole.EXCEPINFO
			if errors.As(oleErr.SubError(), &ex) {
				scode := uint32(ex.SCODE())
				if scode == hresultFileNotFound || scode == hresultPathNotFound {
					return true
				}
			}
		}
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "0x80070002") || strings.Contains(msg, "0x80070003") ||
		strings.Contains(msg, "cannot find the file") || strings.Contains(msg, "cannot find the path") ||
		strings.Contains(msg, "no puede encontrar el archivo") || strings.Contains(msg, "no puede encontrar la ruta")
}

func withTaskService(ctx context.Context, fn func(svc *ole.IDispatch) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	shouldUninit := true
	if err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED); err != nil {
		var oleErr *ole.OleError
		if errors.As(err, &oleErr) {
			code := uint32(oleErr.Code())
			switch code {
			case sFalse:
				shouldUninit = true
			case rpcEChangedMode:
				shouldUninit = false
			default:
				return fmt.Errorf("CoInitializeEx failed: %w", err)
			}
		} else {
			return fmt.Errorf("CoInitializeEx failed: %w", err)
		}
	}
	if shouldUninit {
		defer ole.CoUninitialize()
	}

	unknown, err := oleutil.CreateObject("Schedule.Service")
	if err != nil {
		return fmt.Errorf("create Schedule.Service COM object: %w", err)
	}
	defer unknown.Release()

	svc, err := unknown.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return fmt.Errorf("query IDispatch on Schedule.Service: %w", err)
	}
	defer svc.Release()

	res, err := oleutil.CallMethod(svc, "Connect")
	if err != nil {
		return fmt.Errorf("connect Task Scheduler service: %w", err)
	}
	if res != nil {
		_ = res.Clear()
	}

	return fn(svc)
}

func getFolder(svc *ole.IDispatch, path string) (*ole.IDispatch, error) {
	v, err := oleutil.CallMethod(svc, "GetFolder", path)
	if err != nil {
		return nil, err
	}
	if v == nil || v.VT != ole.VT_DISPATCH {
		if v != nil {
			_ = v.Clear()
		}
		return nil, fmt.Errorf("unexpected GetFolder(%s) result", path)
	}
	disp := v.ToIDispatch()
	disp.AddRef()
	_ = v.Clear()
	return disp, nil
}

func getOrCreateFolder(svc *ole.IDispatch) (*ole.IDispatch, error) {
	folder, err := getFolder(svc, TaskFolder)
	if err == nil {
		return folder, nil
	}
	if !isCOMNotFound(err) {
		return nil, fmt.Errorf("get folder %s: %w", TaskFolder, err)
	}

	root, rErr := getFolder(svc, `\`)
	if rErr != nil {
		return nil, fmt.Errorf("get root task folder: %w", rErr)
	}
	defer root.Release()

	name := strings.TrimPrefix(TaskFolder, `\`)
	created, cErr := oleutil.CallMethod(root, "CreateFolder", name, "")
	if cErr != nil {
		// Retry in case of concurrent creation.
		if retry, retryErr := getFolder(svc, TaskFolder); retryErr == nil {
			return retry, nil
		}
		return nil, fmt.Errorf("create folder %s: %w", TaskFolder, cErr)
	}
	if created != nil && created.VT == ole.VT_DISPATCH {
		disp := created.ToIDispatch()
		disp.AddRef()
		_ = created.Clear()
		return disp, nil
	}
	if created != nil {
		_ = created.Clear()
	}
	return getFolder(svc, TaskFolder)
}

func deleteTasksForJobInFolder(folder *ole.IDispatch, jobID, keepName string) error {
	tasksVar, err := oleutil.CallMethod(folder, "GetTasks", taskEnumHidden)
	if err != nil {
		return nil
	}
	if tasksVar == nil || tasksVar.VT != ole.VT_DISPATCH {
		if tasksVar != nil {
			_ = tasksVar.Clear()
		}
		return nil
	}
	tasks := tasksVar.ToIDispatch()
	tasks.AddRef()
	_ = tasksVar.Clear()
	defer tasks.Release()

	countVar, err := oleutil.GetProperty(tasks, "Count")
	if err != nil {
		return nil
	}
	count := int(countVar.Val)
	_ = countVar.Clear()

	var toDelete []string
	for i := 1; i <= count; i++ {
		itemVar, err := oleutil.GetProperty(tasks, "Item", i)
		if err != nil {
			continue
		}
		if itemVar != nil && itemVar.VT == ole.VT_DISPATCH {
			task := itemVar.ToIDispatch()
			if nameVar, nErr := oleutil.GetProperty(task, "Name"); nErr == nil {
				name := strings.TrimSpace(nameVar.ToString())
				_ = nameVar.Clear()
				if name != "" && name != keepName && extractJobID(name) == jobID {
					toDelete = append(toDelete, name)
				}
			}
		}
		if itemVar != nil {
			_ = itemVar.Clear()
		}
	}

	for _, name := range toDelete {
		res, dErr := oleutil.CallMethod(folder, "DeleteTask", name, 0)
		if res != nil {
			_ = res.Clear()
		}
		if dErr != nil && !isCOMNotFound(dErr) {
			return fmt.Errorf("delete scheduled task %s\\%s: %w", TaskFolder, name, dErr)
		}
	}
	return nil
}

// SyncJob creates, updates, or deletes the Windows Scheduled Task for a job.
func (m *Manager) SyncJob(ctx context.Context, job store.Job) error {
	sched, err := ParseSchedule(job.ScheduleCronOrInterval)
	if err != nil {
		return err
	}
	if !job.Enabled || sched.IsManual() {
		return m.DeleteJob(ctx, job.ID)
	}
	if strings.TrimSpace(m.CLIPath) == "" {
		return fmt.Errorf("novasync-cli path is not configured for Task Scheduler")
	}

	xmlStr, err := buildTaskXMLString(job, sched, m.CLIPath, m.DBPath)
	if err != nil {
		return err
	}

	shortName := TaskShortName(job)
	return withTaskService(ctx, func(svc *ole.IDispatch) error {
		folder, err := getOrCreateFolder(svc)
		if err != nil {
			return err
		}
		defer folder.Release()

		if err := deleteTasksForJobInFolder(folder, job.ID, shortName); err != nil {
			return err
		}

		res, err := oleutil.CallMethod(
			folder,
			"RegisterTask",
			shortName,
			xmlStr,
			taskCreateOrUpdate,
			nil,
			nil,
			taskLogonInteractiveToken,
			"",
		)
		if err != nil {
			return fmt.Errorf("register scheduled task %s\\%s: %w", TaskFolder, shortName, err)
		}
		if res != nil {
			_ = res.Clear()
		}
		return nil
	})
}

// DeleteJob removes the scheduled task for jobID if it exists (both legacy <id> and "<name> - <id>").
func (m *Manager) DeleteJob(ctx context.Context, jobID string) error {
	if strings.TrimSpace(jobID) == "" {
		return nil
	}
	return withTaskService(ctx, func(svc *ole.IDispatch) error {
		folder, err := getFolder(svc, TaskFolder)
		if err != nil {
			if isCOMNotFound(err) {
				return nil
			}
			return fmt.Errorf("open folder %s: %w", TaskFolder, err)
		}
		defer folder.Release()

		return deleteTasksForJobInFolder(folder, jobID, "")
	})
}

// DeleteAll removes every scheduled task under \NovaSync\ (used during uninstall).
func (m *Manager) DeleteAll(ctx context.Context) error {
	return withTaskService(ctx, func(svc *ole.IDispatch) error {
		folder, err := getFolder(svc, TaskFolder)
		if err != nil {
			if isCOMNotFound(err) {
				return nil
			}
			return fmt.Errorf("open folder %s: %w", TaskFolder, err)
		}
		defer folder.Release()

		tasksVar, err := oleutil.CallMethod(folder, "GetTasks", taskEnumHidden)
		if err != nil {
			return fmt.Errorf("enumerate tasks in %s: %w", TaskFolder, err)
		}
		if tasksVar == nil || tasksVar.VT != ole.VT_DISPATCH {
			if tasksVar != nil {
				_ = tasksVar.Clear()
			}
			return nil
		}
		tasks := tasksVar.ToIDispatch()
		tasks.AddRef()
		_ = tasksVar.Clear()
		defer tasks.Release()

		countVar, err := oleutil.GetProperty(tasks, "Count")
		if err != nil {
			return fmt.Errorf("get task count: %w", err)
		}
		count := int(countVar.Val)
		_ = countVar.Clear()

		names := make([]string, 0, count)
		for i := 1; i <= count; i++ {
			itemVar, err := oleutil.GetProperty(tasks, "Item", i)
			if err != nil {
				continue
			}
			if itemVar != nil && itemVar.VT == ole.VT_DISPATCH {
				task := itemVar.ToIDispatch()
				if nameVar, nErr := oleutil.GetProperty(task, "Name"); nErr == nil {
					if name := strings.TrimSpace(nameVar.ToString()); name != "" {
						names = append(names, name)
					}
					_ = nameVar.Clear()
				}
			}
			if itemVar != nil {
				_ = itemVar.Clear()
			}
		}

		for _, name := range names {
			res, dErr := oleutil.CallMethod(folder, "DeleteTask", name, 0)
			if res != nil {
				_ = res.Clear()
			}
			if dErr != nil && !isCOMNotFound(dErr) {
				return fmt.Errorf("delete scheduled task %s\\%s: %w", TaskFolder, name, dErr)
			}
		}
		return nil
	})
}

// QueryJob queries the live Windows Task Scheduler status for a single job ID.
func (m *Manager) QueryJob(ctx context.Context, jobID string) (TaskStatus, error) {
	all, err := m.ListAll(ctx)
	if err != nil {
		return TaskStatus{}, err
	}
	if st, ok := all[jobID]; ok {
		return st, nil
	}
	return TaskStatus{Exists: false}, nil
}

func formatVariantDate(v *ole.VARIANT) string {
	if v == nil || v.VT == ole.VT_EMPTY || v.VT == ole.VT_NULL {
		return ""
	}
	t, err := ole.GetVariantDate(uint64(v.Val))
	if err != nil || t.Year() <= 1900 {
		return ""
	}
	return t.Local().Format(time.RFC3339Nano)
}

// ListAll queries all tasks under \NovaSync\ via native Task Scheduler COM API.
func (m *Manager) ListAll(ctx context.Context) (map[string]TaskStatus, error) {
	result := make(map[string]TaskStatus)
	err := withTaskService(ctx, func(svc *ole.IDispatch) error {
		folder, err := getFolder(svc, TaskFolder)
		if err != nil {
			if isCOMNotFound(err) {
				return nil
			}
			return fmt.Errorf("open folder %s: %w", TaskFolder, err)
		}
		defer folder.Release()

		tasksVar, err := oleutil.CallMethod(folder, "GetTasks", taskEnumHidden)
		if err != nil {
			return fmt.Errorf("enumerate tasks in %s: %w", TaskFolder, err)
		}
		if tasksVar == nil || tasksVar.VT != ole.VT_DISPATCH {
			if tasksVar != nil {
				_ = tasksVar.Clear()
			}
			return nil
		}
		tasks := tasksVar.ToIDispatch()
		tasks.AddRef()
		_ = tasksVar.Clear()
		defer tasks.Release()

		countVar, err := oleutil.GetProperty(tasks, "Count")
		if err != nil {
			return fmt.Errorf("get task count: %w", err)
		}
		count := int(countVar.Val)
		_ = countVar.Clear()

		for i := 1; i <= count; i++ {
			itemVar, err := oleutil.GetProperty(tasks, "Item", i)
			if err != nil {
				continue
			}
			if itemVar != nil && itemVar.VT == ole.VT_DISPATCH {
				task := itemVar.ToIDispatch()
				task.AddRef()
				_ = itemVar.Clear()
				func(t *ole.IDispatch) {
					defer t.Release()

					nameVar, nErr := oleutil.GetProperty(t, "Name")
					if nErr != nil {
						return
					}
					name := strings.TrimSpace(nameVar.ToString())
					_ = nameVar.Clear()
					if name == "" {
						return
					}

					st := TaskStatus{Exists: true, State: "Unknown"}
					if stateVar, sErr := oleutil.GetProperty(t, "State"); sErr == nil {
						stateCode := int(stateVar.Val)
						if label, ok := taskStateNames[stateCode]; ok {
							st.State = label
						}
						_ = stateVar.Clear()
					}
					if enabledVar, eErr := oleutil.GetProperty(t, "Enabled"); eErr == nil {
						st.Enabled = enabledVar.Val != 0
						_ = enabledVar.Clear()
					}
					if lastVar, lErr := oleutil.GetProperty(t, "LastRunTime"); lErr == nil {
						st.LastRunTime = formatVariantDate(lastVar)
						_ = lastVar.Clear()
					}
					if nextVar, nxErr := oleutil.GetProperty(t, "NextRunTime"); nxErr == nil {
						st.NextRunTime = formatVariantDate(nextVar)
						_ = nextVar.Clear()
					}
					if resVar, rErr := oleutil.GetProperty(t, "LastTaskResult"); rErr == nil {
						st.LastTaskResult = int(int32(resVar.Val))
						_ = resVar.Clear()
					}

					result[extractJobID(name)] = st
				}(task)
			} else if itemVar != nil {
				_ = itemVar.Clear()
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
