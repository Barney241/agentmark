package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/Barney241/agentmark/internal/client"
	"github.com/Barney241/agentmark/internal/discover"
	"github.com/Barney241/agentmark/internal/model"
	"github.com/Barney241/agentmark/internal/registry/clicmd"
)

const emptyConfirmation = "submit empty"

const answerRequired = "an answer is required"

var errAlreadySubmitted = errors.New("already submitted")

func init() {
	clicmd.Register(clicmd.Command{Name: "submit", Summary: "Submit a task once: agentmark submit [--show] [--yes --answer1 A --answer2 B] [TASK]", Run: runSubmit})
}

type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

type submitOptions struct {
	show        bool
	yes         bool
	allowEmpty  bool
	answers     [2]string
	transcripts multiFlag
	taskID      string
}

func parseSubmit(env *clicmd.Env, args []string) (submitOptions, error) {
	var opts submitOptions
	flags := flag.NewFlagSet("submit", flag.ContinueOnError)
	flags.SetOutput(env.Stderr)
	flags.BoolVar(&opts.show, "show", false, "write the full redacted payload to .agentmark/upload-preview.json and open it in $PAGER")
	flags.BoolVar(&opts.yes, "yes", false, "upload without the confirmation prompt (needs --answer1 and --answer2)")
	flags.BoolVar(&opts.allowEmpty, "empty", false, "with --yes: allow submitting an empty diff")
	flags.StringVar(&opts.answers[0], "answer1", "", client.Questions[0])
	flags.StringVar(&opts.answers[1], "answer2", "", client.Questions[1])
	flags.Var(&opts.transcripts, "transcripts", "extra transcript directory (repeatable)")
	if err := flags.Parse(args); err != nil {
		return opts, err
	}
	if flags.NArg() > 1 {
		return opts, errors.New("usage: agentmark submit [flags] [TASK]")
	}
	opts.taskID = flags.Arg(0)
	if opts.yes && (strings.TrimSpace(opts.answers[0]) == "" || strings.TrimSpace(opts.answers[1]) == "") {
		return opts, errors.New("--yes needs both --answer1 and --answer2")
	}
	return opts, nil
}

func runSubmit(ctx context.Context, env *clicmd.Env, args []string) error {
	opts, err := parseSubmit(env, args)
	if err != nil {
		return err
	}
	c, err := authedClient(env)
	if err != nil {
		return err
	}
	status, err := c.Status(ctx)
	if client.IsCode(err, client.CodeNotStarted) {
		return errors.New(notStartedYet)
	}
	if err != nil {
		return explain(err)
	}
	ask := newPrompter(env)
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	target, local, err := resolveSubmitTarget(ctx, ask, status, cwd, opts.taskID)
	if err != nil {
		return err
	}
	diff, err := client.BuildDiff(ctx, local.Dir, local.Root)
	if err != nil {
		return err
	}
	if diff.Empty() {
		if err := confirmEmpty(env, ask, opts); err != nil {
			return err
		}
	}
	answers, err := collectAnswers(env, ask, opts)
	if err != nil {
		return err
	}
	payload, err := client.BuildPayload(ctx, client.PayloadInput{
		Task: local, Diff: diff, Answers: answers, StartedAt: status.StartedAt, Now: time.Now(),
		ExtraRoots: opts.transcripts, OtherTasks: otherTaskRefs(ctx, status, target, cwd), RedactExtra: env.Config.RedactExtra, Version: env.Version,
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "\nSubmitting %d-%s\n", target.Position, target.TaskID)
	payload.WritePreview(env.Stdout)
	if opts.show {
		if err := showPreview(env, payload, local.Dir); err != nil {
			return err
		}
	}
	if !opts.yes {
		ok, err := ask.confirm(client.ConsentPrompt)
		if err != nil {
			return err
		}
		if !ok {
			fmt.Fprintln(env.Stdout, "Nothing uploaded.")
			return nil
		}
	}
	result, err := c.Submit(ctx, payload.Meta, payload.Patch, payload.Trajectory)
	if client.IsCode(err, client.CodeAlreadySubmitted) {
		return errAlreadySubmitted
	}
	if err != nil {
		return explain(err)
	}
	fmt.Fprintln(env.Stdout, "Submitted. Your report:")
	fmt.Fprintln(env.Stdout, result.ReportURL)
	if after, err := c.Status(ctx); err == nil {
		fmt.Fprintln(env.Stdout, afterSubmit(after, folderFinder(ctx, cwd, env.Config.SessionCode)))
	}
	return nil
}

func resolveSubmitTarget(ctx context.Context, ask *prompter, status client.Status, cwd, taskID string) (client.StatusTask, client.LocalTask, error) {
	var target client.StatusTask
	if local, ok := client.FindLocalTask(ctx, cwd); ok && taskID == "" {
		task, found := status.Task(local.Meta.AssignmentTaskID)
		if !found {
			return target, local, errors.New("this task dir does not belong to your run")
		}
		if task.Submitted() {
			return target, local, errAlreadySubmitted
		}
		if local.Root != task.RootCommit {
			return target, local, errors.New("this repo's root commit does not match the assignment")
		}
		return task, local, nil
	}
	target, err := pickTask(ask, status, taskID)
	if err != nil {
		return target, client.LocalTask{}, err
	}
	dir, ok := client.LocateTaskDir(ctx, cwd, target)
	if !ok {
		return target, client.LocalTask{}, fmt.Errorf("cannot find the folder %s from here: cd into agentmark-<CODE>/%s and run `agentmark submit` there", client.TaskDirName(target.Position, target.TaskID), client.TaskDirName(target.Position, target.TaskID))
	}
	local, ok := client.FindLocalTask(ctx, dir)
	if !ok {
		return target, local, fmt.Errorf("%s is missing .agentmark/task.json; run `agentmark start` again", dir)
	}
	return target, local, nil
}

func pickTask(ask *prompter, status client.Status, taskID string) (client.StatusTask, error) {
	if taskID != "" {
		for _, task := range status.Tasks {
			if task.TaskID == taskID {
				if task.Submitted() {
					return task, errAlreadySubmitted
				}
				return task, nil
			}
		}
		return client.StatusTask{}, fmt.Errorf("%s is not one of your tasks", taskID)
	}
	open := status.Open()
	if len(open) == 0 {
		return client.StatusTask{}, errors.New("no unsubmitted tasks left: run `agentmark status` for your report link")
	}
	fmt.Fprintln(ask.out, "Unsubmitted tasks:")
	for i, task := range open {
		fmt.Fprintf(ask.out, "  %d) %s  %s\n", i+1, task.TaskID, task.Title)
	}
	answer, err := ask.ask("Which task? ")
	if err != nil {
		return client.StatusTask{}, err
	}
	if n, err := strconv.Atoi(answer); err == nil && n >= 1 && n <= len(open) {
		return open[n-1], nil
	}
	for _, task := range open {
		if task.TaskID == answer {
			return task, nil
		}
	}
	return client.StatusTask{}, fmt.Errorf("%q is not an unsubmitted task", answer)
}

func confirmEmpty(env *clicmd.Env, ask *prompter, opts submitOptions) error {
	fmt.Fprintln(env.Stdout, "warning: "+client.EmptyDiffLine)
	if opts.yes {
		if opts.allowEmpty {
			return nil
		}
		return errors.New("refusing to submit an empty diff with --yes; add --empty to confirm")
	}
	answer, err := ask.ask(fmt.Sprintf("Type %q to continue: ", emptyConfirmation))
	if err != nil {
		return err
	}
	if answer != emptyConfirmation {
		return errors.New("not confirmed; nothing uploaded")
	}
	return nil
}

func collectAnswers(env *clicmd.Env, ask *prompter, opts submitOptions) ([]model.Answer, error) {
	answers := make([]model.Answer, len(client.Questions))
	for i, question := range client.Questions {
		text := strings.TrimSpace(opts.answers[i])
		if text == "" {
			fmt.Fprintf(env.Stdout, "\n%d. %s\n", i+1, question)
		}
		for attempt := 0; text == ""; attempt++ {
			if attempt > 0 {
				fmt.Fprintln(env.Stdout, answerRequired)
			}
			answer, err := ask.ask("> ")
			if err != nil {
				return nil, err
			}
			text = strings.TrimSpace(answer)
		}
		clipped, cut := client.ClipAnswer(text)
		if cut {
			fmt.Fprintf(env.Stdout, "answer %d cut at %d characters\n", i+1, client.MaxAnswerChars)
		}
		answers[i] = model.Answer{Q: question, A: clipped}
	}
	return answers, nil
}

func otherTaskRefs(ctx context.Context, status client.Status, target client.StatusTask, cwd string) []discover.TaskRef {
	var refs []discover.TaskRef
	for _, task := range status.Tasks {
		if task.AssignmentTaskID == target.AssignmentTaskID {
			continue
		}
		ref := discover.TaskRef{ID: task.TaskID, RootCommit: task.RootCommit}
		if dir, ok := client.LocateTaskDir(ctx, cwd, task); ok {
			ref.Dir = dir
			if meta, err := client.ReadTaskJSON(dir); err == nil {
				ref.Token = meta.TaskToken
			}
		}
		refs = append(refs, ref)
	}
	return refs
}

func showPreview(env *clicmd.Env, payload client.Payload, taskDir string) error {
	file, err := payload.SavePreview(taskDir)
	if err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "Full payload written to %s\n", file)
	pager := strings.Fields(os.Getenv("PAGER"))
	if len(pager) == 0 {
		return nil
	}
	cmd := exec.CommandContext(context.Background(), pager[0], append(pager[1:], file)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, env.Stdout, env.Stderr
	return cmd.Run()
}
