//go:build android && cgo && drive_cgo

package main

/*
#include <jni.h>
#include <stdlib.h>

typedef struct {
 JavaVM *vm;
 jclass cls;
 jmethodID launch;
} playback;

static inline playback *bindPlayer(JNIEnv *env, jclass cls) {
 playback *p = calloc(1,sizeof(playback));
 if (!p) return NULL;
 if ((*env)->GetJavaVM(env,&p->vm)!=JNI_OK) goto fail;
 p->launch=(*env)->GetStaticMethodID(env,cls,"launch","(Ljava/lang/String;J)Z");
 if (!p->launch) goto fail;
 p->cls=(*env)->NewGlobalRef(env,cls);
 if (p->cls) return p;
fail:
 if ((*env)->ExceptionCheck(env)) (*env)->ExceptionClear(env);
 free(p);
 return NULL;
}

static inline int playVideo(playback *p, const char *url, jlong ms) {
 JNIEnv *env=NULL;
 int attached=0, result=0;
 jint state=(*p->vm)->GetEnv(p->vm,(void**)&env,JNI_VERSION_1_6);
 if (state==JNI_EDETACHED) {
   if ((*p->vm)->AttachCurrentThread(p->vm,&env,NULL)!=JNI_OK) return 0;
   attached=1;
 } else if (state!=JNI_OK) return 0;
 jstring value=(*env)->NewStringUTF(env,url);
 if (value) {
   result=(*env)->CallStaticBooleanMethod(env,p->cls,p->launch,value,ms);
   (*env)->DeleteLocalRef(env,value);
 }
 if ((*env)->ExceptionCheck(env)) {
   (*env)->ExceptionClear(env);
   result=0;
 }
 if (attached) (*p->vm)->DetachCurrentThread(p->vm);
 return result;
}
static inline const char *playURL(JNIEnv *env, jstring url) {
 return (*env)->GetStringUTFChars(env,url,NULL);
}
static inline void freePlayURL(JNIEnv *env, jstring url, const char *s) {
 (*env)->ReleaseStringUTFChars(env,url,s);
}
*/
import "C"

import (
	"sync"
	"unsafe"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/httpapi"
)

var bindPlayerOnce sync.Once

//export Java_drive_host_NativePlayer_bind
func Java_drive_host_NativePlayer_bind(env *C.JNIEnv, class C.jclass) {
	bindPlayerOnce.Do(func() {
		p := C.bindPlayer(env, class)
		if p == nil {
			return
		}
		httpapi.NativeLaunch = func(url string, ms int64) bool {
			str := C.CString(url)
			defer C.free(unsafe.Pointer(str))
			return C.playVideo(p, str, C.jlong(ms)) != 0
		}
	})
}

//export Java_drive_host_NativePlayer_progress
func Java_drive_host_NativePlayer_progress(env *C.JNIEnv, class C.jclass, url C.jstring, ms, duration C.jlong, end C.jint) {
	p := C.playURL(env, url)
	if p != nil {
		httpapi.NativeProgress(C.GoString(p), int64(ms), int64(duration), int(end))
		C.freePlayURL(env, url, p)
	}
}
