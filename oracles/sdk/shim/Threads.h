/* A pthread stand-in for the threading header of SDK releases before 21.02, which only know Windows.
   build.sh copies it over the original, so that the multithreaded match finder and the block threads
   of those releases can run elsewhere. Only names and meaning of the interface are taken over. */
#ifndef SHIM_THREADS_H
#define SHIM_THREADS_H

#include <pthread.h>
#include <stdlib.h>

#if __has_include("7zTypes.h")
#include "7zTypes.h"
#else
#include "Types.h"
#endif

#ifdef SHIM_NEEDS_WRES
typedef int WRes;
#endif

#ifndef MY_STD_CALL
#define MY_STD_CALL
#endif

typedef void *LPVOID;

/* ---- threads ---- */

typedef int LONG;
typedef int HRESULT;
#define HRESULT_FROM_WIN32(x) (x)
#ifndef E_INVALIDARG
#define E_INVALIDARG ((HRESULT)0x80070057)
#endif

typedef unsigned THREAD_FUNC_RET_TYPE;
#define THREAD_FUNC_CALL_TYPE
#define THREAD_FUNC_DECL THREAD_FUNC_RET_TYPE
typedef THREAD_FUNC_RET_TYPE (*THREAD_FUNC_TYPE)(void *);

typedef struct { pthread_t t; int live; } CThread;
#define Thread_Construct(p) ((p)->live = 0)
#define Thread_WasCreated(p) ((p)->live != 0)

typedef struct { THREAD_FUNC_TYPE f; void *arg; } ShimStart;
static inline void *Shim_Run(void *q)
{
  ShimStart s = *(ShimStart *)q;
  free(q);
  s.f(s.arg);
  return NULL;
}
static inline WRes Thread_Create(CThread *p, THREAD_FUNC_TYPE f, LPVOID arg)
{
  ShimStart *s = (ShimStart *)malloc(sizeof *s);
  s->f = f; s->arg = arg;
  int r = pthread_create(&p->t, NULL, Shim_Run, s);
  p->live = (r == 0);
  return r;
}
static inline WRes Thread_Wait(CThread *p) { return pthread_join(p->t, NULL); }
static inline WRes Thread_Close(CThread *p) { p->live = 0; return 0; }

/* ---- events and semaphores: one counter with a ceiling ---- */

typedef struct { pthread_mutex_t m; pthread_cond_t c; unsigned n, max; int manual, live; } ShimGate;

static inline WRes Shim_New(ShimGate *g, unsigned n, unsigned max, int manual)
{
  pthread_mutex_init(&g->m, NULL);
  pthread_cond_init(&g->c, NULL);
  g->n = n; g->max = max; g->manual = manual; g->live = 1;
  return 0;
}
static inline WRes Shim_Wait(ShimGate *g)
{
  pthread_mutex_lock(&g->m);
  while (g->n == 0)
    pthread_cond_wait(&g->c, &g->m);
  if (!g->manual)
    g->n--;
  pthread_mutex_unlock(&g->m);
  return 0;
}
static inline WRes Shim_Add(ShimGate *g, unsigned k)
{
  pthread_mutex_lock(&g->m);
  g->n = (g->max - g->n < k) ? g->max : g->n + k;
  pthread_cond_broadcast(&g->c);
  pthread_mutex_unlock(&g->m);
  return 0;
}
static inline WRes Shim_Zero(ShimGate *g)
{
  pthread_mutex_lock(&g->m);
  g->n = 0;
  pthread_mutex_unlock(&g->m);
  return 0;
}
static inline WRes Shim_Close(ShimGate *g)
{
  if (g->live) { pthread_cond_destroy(&g->c); pthread_mutex_destroy(&g->m); }
  g->live = 0;
  return 0;
}

typedef ShimGate CEvent;
typedef CEvent CAutoResetEvent;
typedef CEvent CManualResetEvent;
#define Event_Construct(p) ((p)->live = 0)
#define Event_IsCreated(p) ((p)->live != 0)
#define Event_Set(p) Shim_Add(p, 1)
#define Event_Reset(p) Shim_Zero(p)
#define Event_Wait(p) Shim_Wait(p)
#define Event_Close(p) Shim_Close(p)
#define ManualResetEvent_Create(p, s) Shim_New(p, (s) ? 1 : 0, 1, 1)
#define ManualResetEvent_CreateNotSignaled(p) Shim_New(p, 0, 1, 1)
#define AutoResetEvent_Create(p, s) Shim_New(p, (s) ? 1 : 0, 1, 0)
#define AutoResetEvent_CreateNotSignaled(p) Shim_New(p, 0, 1, 0)

typedef ShimGate CSemaphore;
#define Semaphore_Construct(p) ((p)->live = 0)
#define Semaphore_IsCreated(p) ((p)->live != 0)
#define Semaphore_Create(p, n, max) Shim_New(p, n, max, 0)
#define Semaphore_ReleaseN(p, k) Shim_Add(p, k)
#define Semaphore_Release1(p) Shim_Add(p, 1)
#define Semaphore_Wait(p) Shim_Wait(p)
#define Semaphore_Close(p) Shim_Close(p)

typedef pthread_mutex_t CCriticalSection;
static inline WRes CriticalSection_Init(CCriticalSection *p) { return pthread_mutex_init(p, NULL); }
#define CriticalSection_Delete(p) pthread_mutex_destroy(p)
#define CriticalSection_Enter(p) pthread_mutex_lock(p)
#define CriticalSection_Leave(p) pthread_mutex_unlock(p)

#define InterlockedIncrement(p) __sync_add_and_fetch(p, 1)

#endif
