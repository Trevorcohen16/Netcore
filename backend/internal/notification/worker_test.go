package notification

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"
)

type fakeStore struct { claimed []Event; completed []string; retries []string; terminal []bool }
func (f *fakeStore) Claim(context.Context,string,int,time.Duration)([]Event,error){ x:=f.claimed; f.claimed=nil; return x,nil }
func (f *fakeStore) Complete(_ context.Context,id,_ string)error{f.completed=append(f.completed,id);return nil}
func (f *fakeStore) Retry(_ context.Context,id,_ string,_ time.Time,_ string,terminal bool)error{f.retries=append(f.retries,id);f.terminal=append(f.terminal,terminal);return nil}
type fakeDispatcher struct{ err error; calls int }
func (d *fakeDispatcher) Dispatch(context.Context,Event)error{d.calls++;return d.err}

func TestProcessAcknowledgesSuccessfulDelivery(t *testing.T){
	s:=&fakeStore{}; d:=&fakeDispatcher{}
	w:=testWorker(s,d)
	w.process(context.Background(),Event{ID:"event-1",Attempts:1})
	if d.calls!=1 || len(s.completed)!=1 || s.completed[0]!="event-1"{t.Fatalf("unexpected success state: calls=%d completed=%v",d.calls,s.completed)}
}
func TestProcessSchedulesTransientRetry(t *testing.T){
	s:=&fakeStore{}; d:=&fakeDispatcher{err:errors.New("provider response leaked secret")}
	w:=testWorker(s,d); w.process(context.Background(),Event{ID:"event-2",Attempts:1})
	if len(s.retries)!=1 || s.terminal[0]{t.Fatalf("transient error should be retried: retries=%v terminal=%v",s.retries,s.terminal)}
}
func TestProcessStopsPermanentFailure(t *testing.T){
	s:=&fakeStore{}; d:=&fakeDispatcher{err:PermanentError{Err:errors.New("invalid recipient")}}
	w:=testWorker(s,d); w.process(context.Background(),Event{ID:"event-3",Attempts:1})
	if len(s.retries)!=1 || !s.terminal[0]{t.Fatalf("permanent error should be terminal: retries=%v terminal=%v",s.retries,s.terminal)}
}
func TestProcessStopsPointerPermanentFailure(t *testing.T){
	s:=&fakeStore{}; d:=&fakeDispatcher{err:&PermanentError{Err:errors.New("invalid recipient")}}
	w:=testWorker(s,d); w.process(context.Background(),Event{ID:"event-pointer-permanent",Attempts:1})
	if len(s.retries)!=1 || !s.terminal[0] { t.Fatalf("pointer permanent error should be terminal: retries=%v terminal=%v",s.retries,s.terminal) }
}
func TestProcessStopsAtAttemptLimit(t *testing.T){
	s:=&fakeStore{}; d:=&fakeDispatcher{err:errors.New("temporary")}
	w:=testWorker(s,d); w.maxAttempts=2
	w.process(context.Background(),Event{ID:"event-4",Attempts:2})
	if len(s.retries)!=1 || !s.terminal[0]{t.Fatalf("attempt limit should be terminal: retries=%v terminal=%v",s.retries,s.terminal)}
}
func TestBackoffIsBounded(t *testing.T){
	w:=testWorker(&fakeStore{},&fakeDispatcher{})
	for i:=1;i<30;i++ {if got:=w.backoff(i);got<0 || got>36*time.Second{t.Fatalf("backoff outside jittered cap: %s",got)}}
}
func testWorker(s store,d Dispatcher)*Worker{return &Worker{store:s,dispatcher:d,logger:slog.New(slog.NewTextHandler(io.Discard,nil)),workerID:"test-worker",maxAttempts:8,baseBackoff:time.Second,maxBackoff:30*time.Second}}
