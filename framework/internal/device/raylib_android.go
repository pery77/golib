//go:build !js && android

package device

/*
#cgo LDFLAGS: -llog -landroid -lEGL

#include <stdbool.h>
#include <stdlib.h>
#include <string.h>
#include <jni.h>
#include <EGL/egl.h>
#include <android/configuration.h>
#include <android/input.h>
#include <android/log.h>
#include <android/looper.h>
#include <android/native_activity.h>
#include <android/native_window.h>
#include <android/rect.h>
#include <android/sensor.h>
#include <android/window.h>
#include <pthread.h>

// The fields of native_app_glue's struct android_app that GoLib reads, in its
// order, from android_native_app_glue.h, which raylib-go builds and which has
// kept this layout for as long as the NDK has had it. raylib keeps the struct
// and hands it over through GetAndroidApp.
struct golib_app {
	void* userData;
	void (*onAppCmd)(struct golib_app* app, int32_t cmd);
	int32_t (*onInputEvent)(struct golib_app* app, AInputEvent* event);
	ANativeActivity* activity;
	AConfiguration* config;
	void* savedState;
	size_t savedStateSize;
	ALooper* looper;
	AInputQueue* inputQueue;
	ANativeWindow* window;
	ARect contentRect;
	int activityState;
	int destroyRequested;
};

struct golib_poll_source {
	int32_t id;
	struct golib_app* app;
	void (*process)(struct golib_app* app, struct golib_poll_source* source);
};

extern struct golib_app* GetAndroidApp(void);

// raylib's own, which GoLib calls as the app comes and goes.
extern bool IsAudioDeviceReady(void);
extern float GetMasterVolume(void);
extern void SetMasterVolume(float volume);

// golib_jni returns the Java environment of this thread, attached to the
// activity's Java machine, with a frame for the references the call makes,
// which golib_jni_done frees: a thread attached from C keeps them until it
// detaches, and the game's thread never does.
static JNIEnv* golib_jni(void) {
	ANativeActivity* activity = GetAndroidApp()->activity;
	JNIEnv* env = NULL;
	(*activity->vm)->AttachCurrentThread(activity->vm, &env, NULL);
	(*env)->PushLocalFrame(env, 16);
	return env;
}

static int golib_jni_done(JNIEnv* env, int failed) {
	(*env)->PopLocalFrame(env, NULL);
	return failed;
}

// golib_failed reports whether the last Java call threw, and writes what it
// threw to the log.
static int golib_failed(JNIEnv* env) {
	if ((*env)->ExceptionCheck(env)) {
		(*env)->ExceptionDescribe(env);
		(*env)->ExceptionClear(env);
		return 1;
	}
	return 0;
}

// golib_orientation asks the activity to hold the screen as orientation says:
// 6, sensorLandscape, or 7, sensorPortrait, either way up.
static int golib_orientation(int orientation) {
	ANativeActivity* activity = GetAndroidApp()->activity;
	JNIEnv* env = golib_jni();
	jclass cls = (*env)->GetObjectClass(env, activity->clazz);
	jmethodID set = (*env)->GetMethodID(env, cls, "setRequestedOrientation", "(I)V");
	if (golib_failed(env) || set == NULL) return golib_jni_done(env, 1);
	(*env)->CallVoidMethod(env, activity->clazz, set, orientation);
	return golib_jni_done(env, golib_failed(env));
}

// golib_follow_window lets the window's buffers take the window's own size,
// which raylib fixed to the size the window had as it opened, and returns
// that size, or 0 by 0 while the game has no window. Android then gives the
// game buffers of the window's new size once it turns, instead of stretching
// the old ones over it.
static void golib_follow_window(int* width, int* height) {
	ANativeWindow* window = GetAndroidApp()->window;
	if (window == NULL) {
		*width = 0;
		*height = 0;
		return;
	}
	ANativeWindow_setBuffersGeometry(window, 0, 0, ANativeWindow_getFormat(window));
	*width = ANativeWindow_getWidth(window);
	*height = ANativeWindow_getHeight(window);
}

// golib_open_url asks Android to open url, a web page or a mail to write, in
// the app the player opens such links with, as a view intent.
static int golib_open_url(const char* url) {
	ANativeActivity* activity = GetAndroidApp()->activity;
	JNIEnv* env = golib_jni();
	jclass uriClass = (*env)->FindClass(env, "android/net/Uri");
	if (golib_failed(env) || uriClass == NULL) return golib_jni_done(env, 1);
	jobject uri = (*env)->CallStaticObjectMethod(env, uriClass,
		(*env)->GetStaticMethodID(env, uriClass, "parse", "(Ljava/lang/String;)Landroid/net/Uri;"),
		(*env)->NewStringUTF(env, url));
	if (golib_failed(env) || uri == NULL) return golib_jni_done(env, 1);
	jclass intentClass = (*env)->FindClass(env, "android/content/Intent");
	if (golib_failed(env) || intentClass == NULL) return golib_jni_done(env, 1);
	jobject intent = (*env)->NewObject(env, intentClass,
		(*env)->GetMethodID(env, intentClass, "<init>", "(Ljava/lang/String;Landroid/net/Uri;)V"),
		(*env)->NewStringUTF(env, "android.intent.action.VIEW"), uri);
	if (golib_failed(env) || intent == NULL) return golib_jni_done(env, 1);
	jclass cls = (*env)->GetObjectClass(env, activity->clazz);
	(*env)->CallVoidMethod(env, activity->clazz,
		(*env)->GetMethodID(env, cls, "startActivity", "(Landroid/content/Intent;)V"), intent);
	return golib_jni_done(env, golib_failed(env));
}

// golib_immersive hides the status and navigation bars until the player
// swipes from an edge, and keeps the screen on while the game runs.
static int golib_immersive(void) {
	ANativeActivity* activity = GetAndroidApp()->activity;
	ANativeActivity_setWindowFlags(activity, AWINDOW_FLAG_KEEP_SCREEN_ON | AWINDOW_FLAG_FULLSCREEN, 0);
	JNIEnv* env = golib_jni();
	jclass cls = (*env)->GetObjectClass(env, activity->clazz);
	jobject window = (*env)->CallObjectMethod(env, activity->clazz,
		(*env)->GetMethodID(env, cls, "getWindow", "()Landroid/view/Window;"));
	if (golib_failed(env) || window == NULL) return golib_jni_done(env, 1);
	jclass windowClass = (*env)->GetObjectClass(env, window);
	jobject decor = (*env)->CallObjectMethod(env, window,
		(*env)->GetMethodID(env, windowClass, "getDecorView", "()Landroid/view/View;"));
	if (golib_failed(env) || decor == NULL) return golib_jni_done(env, 1);
	jclass viewClass = (*env)->GetObjectClass(env, decor);
	// SYSTEM_UI_FLAG_IMMERSIVE_STICKY | FULLSCREEN | HIDE_NAVIGATION and the
	// three LAYOUT flags that keep the layout still as the bars come and go.
	(*env)->CallVoidMethod(env, decor,
		(*env)->GetMethodID(env, viewClass, "setSystemUiVisibility", "(I)V"), 0x1706);
	return golib_jni_done(env, golib_failed(env));
}

// While the player is away, the game is paused by Android (golib_paused) or
// has lost the focus (golib_unfocused), and golib_away keeps the master volume
// it had, to give back; -1 while they play.
static int golib_paused, golib_unfocused;
static float golib_away = -1;
static void (*golib_raylib_cmd)(struct golib_app* app, int32_t cmd);

// golib_quiet silences the game while the player is away, and gives it its
// sound back when they are back.
static void golib_quiet(void) {
	if ((golib_paused || golib_unfocused) && golib_away < 0 && IsAudioDeviceReady()) {
		golib_away = GetMasterVolume();
		SetMasterVolume(0);
	} else if (!golib_paused && !golib_unfocused && golib_away >= 0) {
		if (IsAudioDeviceReady()) SetMasterVolume(golib_away);
		golib_away = -1;
	}
}

// The accelerometer, for Input.Tilt. It runs from the first time the game asks,
// on a thread of its own with a looper of its own, so its events never wake
// the loops that wait on the activity's looper: raylib's, and GoLib's in
// golib_wait_for_window and golib_finish. That thread keeps the latest
// reading; the game reads it under golib_tilt_lock. The sensor is off while
// Android has the game paused, to spare the battery.
static pthread_mutex_t golib_tilt_lock = PTHREAD_MUTEX_INITIALIZER;
static float golib_tilt_x, golib_tilt_y;
static ASensorEventQueue* golib_tilt_queue;
static const ASensor* golib_tilt_sensor;
static int golib_tilt_on;

// golib_tilt_switch turns the sensor's events on or off; the lock is held.
static void golib_tilt_switch(int on) {
	if (golib_tilt_queue == NULL || golib_tilt_on == on) return;
	if (on) {
		ASensorEventQueue_enableSensor(golib_tilt_queue, golib_tilt_sensor);
		ASensorEventQueue_setEventRate(golib_tilt_queue, golib_tilt_sensor, 1000000 / 60);
	} else {
		ASensorEventQueue_disableSensor(golib_tilt_queue, golib_tilt_sensor);
	}
	golib_tilt_on = on;
}

static void golib_tilt_pause(int paused) {
	pthread_mutex_lock(&golib_tilt_lock);
	golib_tilt_switch(!paused);
	pthread_mutex_unlock(&golib_tilt_lock);
}

static void* golib_tilt_thread(void* unused) {
	ALooper* looper = ALooper_prepare(ALOOPER_PREPARE_ALLOW_NON_CALLBACKS);
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
	ASensorManager* manager = ASensorManager_getInstance();
#pragma clang diagnostic pop
	ASensorEventQueue* queue = ASensorManager_createEventQueue(manager, looper, 1, NULL, NULL);
	if (queue == NULL) {
		__android_log_write(ANDROID_LOG_WARN, "GoLib", "could not listen to the accelerometer");
		return NULL;
	}
	pthread_mutex_lock(&golib_tilt_lock);
	golib_tilt_queue = queue;
	golib_tilt_switch(!golib_paused);
	pthread_mutex_unlock(&golib_tilt_lock);
	for (;;) {
		ALooper_pollOnce(-1, NULL, NULL, NULL);
		ASensorEvent events[8];
		ssize_t count;
		while ((count = ASensorEventQueue_getEvents(queue, events, 8)) > 0) {
			pthread_mutex_lock(&golib_tilt_lock);
			golib_tilt_x = events[count - 1].acceleration.x;
			golib_tilt_y = events[count - 1].acceleration.y;
			pthread_mutex_unlock(&golib_tilt_lock);
		}
	}
	return NULL;
}

// golib_tilt_start starts listening to the accelerometer, and returns 0 when
// the phone has none.
static int golib_tilt_start(void) {
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
	ASensorManager* manager = ASensorManager_getInstance();
#pragma clang diagnostic pop
	const ASensor* sensor = ASensorManager_getDefaultSensor(manager, ASENSOR_TYPE_ACCELEROMETER);
	if (sensor == NULL) return 0;
	golib_tilt_sensor = sensor;
	pthread_t thread;
	if (pthread_create(&thread, NULL, golib_tilt_thread, NULL) != 0) return 0;
	pthread_detach(thread);
	return 1;
}

static void golib_tilt_read(float* x, float* y) {
	pthread_mutex_lock(&golib_tilt_lock);
	*x = golib_tilt_x;
	*y = golib_tilt_y;
	pthread_mutex_unlock(&golib_tilt_lock);
}

// golib_rotation returns how far the display is turned from the phone's
// natural orientation, in quarter turns, from Display.getRotation, or -1.
static int golib_rotation(void) {
	ANativeActivity* activity = GetAndroidApp()->activity;
	JNIEnv* env = golib_jni();
	jclass cls = (*env)->GetObjectClass(env, activity->clazz);
	jobject manager = (*env)->CallObjectMethod(env, activity->clazz,
		(*env)->GetMethodID(env, cls, "getWindowManager", "()Landroid/view/WindowManager;"));
	if (golib_failed(env) || manager == NULL) return golib_jni_done(env, 0) - 1;
	jobject display = (*env)->CallObjectMethod(env, manager,
		(*env)->GetMethodID(env, (*env)->GetObjectClass(env, manager), "getDefaultDisplay", "()Landroid/view/Display;"));
	if (golib_failed(env) || display == NULL) return golib_jni_done(env, 0) - 1;
	jint rotation = (*env)->CallIntMethod(env, display,
		(*env)->GetMethodID(env, (*env)->GetObjectClass(env, display), "getRotation", "()I"));
	if (golib_failed(env)) return golib_jni_done(env, 0) - 1;
	golib_jni_done(env, 0);
	return rotation;
}

// golib_cmd sees the activity's commands after raylib. raylib stops the game
// while it hasn't the focus, waiting in its input until it has it back, but
// leaves its sound playing: GoLib silences it from the moment Android pauses
// the game. When the window comes back, raylib binds the same graphics
// context to it, the game's textures and shaders with it, unless Android
// dropped the context, which GoLib reports.
static void golib_cmd(struct golib_app* app, int32_t cmd) {
	golib_raylib_cmd(app, cmd);
	switch (cmd) {
	case 13: // APP_CMD_PAUSE
		golib_paused = 1;
		golib_tilt_pause(1);
		break;
	case 11: // APP_CMD_RESUME
		golib_paused = 0;
		golib_tilt_pause(0);
		break;
	case 7: // APP_CMD_LOST_FOCUS
		__android_log_write(ANDROID_LOG_INFO, "GoLib", "the game lost the focus: it waits, in silence");
		golib_unfocused = 1;
		break;
	case 6: // APP_CMD_GAINED_FOCUS
		__android_log_write(ANDROID_LOG_INFO, "GoLib", "the game has the focus again");
		golib_unfocused = 0;
		if (golib_immersive() != 0) {
			__android_log_write(ANDROID_LOG_WARN, "GoLib", "could not hide the status and navigation bars again");
		}
		break;
	case 15: // APP_CMD_DESTROY
		// raylib's input would wait for the focus for ever, and Android for
		// the game to end: a game taken down while it hasn't the focus ends
		// here, as it would when the player came back.
		if (golib_unfocused) {
			__android_log_write(ANDROID_LOG_INFO, "GoLib", "Android closed the game while the player was away");
			exit(0);
		}
		break;
	case 1: // APP_CMD_INIT_WINDOW, a window again after the player left
		if (eglGetCurrentContext() == EGL_NO_CONTEXT || eglGetError() == EGL_CONTEXT_LOST) {
			__android_log_write(ANDROID_LOG_ERROR, "GoLib", "Android dropped the game's graphics context while the player was away: its pictures are lost, and GoLib can't make them again yet");
		}
		break;
	}
	golib_quiet();
}

// golib_wait_for_window waits, answering Android's events, while the game has
// no window to draw in but still has the focus, as for a moment when the
// screen is locked: raylib would go on running the game unseen.
static void golib_wait_for_window(void) {
	struct golib_app* app = GetAndroidApp();
	while (app->window == NULL && !app->destroyRequested) {
		int events;
		struct golib_poll_source* source = NULL;
		if (ALooper_pollOnce(-1, NULL, &events, (void**)&source) >= 0 && source != NULL) {
			source->process(app, source);
		}
	}
}

// The fingers that landed since the last frame, in order. raylib only keeps
// the fingers down when a frame reads them, so one that landed and lifted
// between two frames would be lost: golib_input sees every event before
// raylib does, and notes each landing here.
#define GOLIB_LANDINGS 16
static int golib_landing_count;
static int32_t golib_landing_pointer[GOLIB_LANDINGS];
static float golib_landing_x[GOLIB_LANDINGS], golib_landing_y[GOLIB_LANDINGS];
static int32_t (*golib_raylib_input)(struct golib_app* app, AInputEvent* event);

// The back button's presses since the last frame. Android sends a press and
// its release together, as the gesture ends, so raylib's keys never show it
// down when a frame looks.
static int golib_back_presses;

static int32_t golib_input(struct golib_app* app, AInputEvent* event) {
	if (AInputEvent_getType(event) == AINPUT_EVENT_TYPE_KEY &&
		AKeyEvent_getKeyCode(event) == AKEYCODE_BACK &&
		AKeyEvent_getAction(event) == AKEY_EVENT_ACTION_DOWN &&
		AKeyEvent_getRepeatCount(event) == 0) {
		golib_back_presses++;
	}
	if (AInputEvent_getType(event) == AINPUT_EVENT_TYPE_MOTION &&
		(AInputEvent_getSource(event) & AINPUT_SOURCE_TOUCHSCREEN) == AINPUT_SOURCE_TOUCHSCREEN) {
		int32_t action = AMotionEvent_getAction(event);
		int32_t kind = action & AMOTION_EVENT_ACTION_MASK;
		if ((kind == AMOTION_EVENT_ACTION_DOWN || kind == AMOTION_EVENT_ACTION_POINTER_DOWN) &&
			golib_landing_count < GOLIB_LANDINGS) {
			size_t index = (action & AMOTION_EVENT_ACTION_POINTER_INDEX_MASK) >> AMOTION_EVENT_ACTION_POINTER_INDEX_SHIFT;
			golib_landing_pointer[golib_landing_count] = AMotionEvent_getPointerId(event, index);
			golib_landing_x[golib_landing_count] = AMotionEvent_getX(event, index);
			golib_landing_y[golib_landing_count] = AMotionEvent_getY(event, index);
			golib_landing_count++;
		}
	}
	return golib_raylib_input(app, event);
}

// golib_listen puts golib_input and golib_cmd in front of raylib's own
// handlers, once raylib has set them, when the window opens.
static void golib_listen(void) {
	struct golib_app* app = GetAndroidApp();
	if (app->onAppCmd != NULL && app->onAppCmd != golib_cmd) {
		golib_raylib_cmd = app->onAppCmd;
		app->onAppCmd = golib_cmd;
	}
	if (app->onInputEvent != NULL && app->onInputEvent != golib_input) {
		golib_raylib_input = app->onInputEvent;
		app->onInputEvent = golib_input;
	}
}

static int golib_landings(void) { return golib_landing_count; }

static void golib_landing(int i, int32_t* pointer, float* x, float* y) {
	*pointer = golib_landing_pointer[i];
	*x = golib_landing_x[i];
	*y = golib_landing_y[i];
}

static void golib_forget_landings(void) { golib_landing_count = 0; }

static int golib_take_back_presses(void) {
	int presses = golib_back_presses;
	golib_back_presses = 0;
	return presses;
}

// golib_language writes the language and the country the phone shows its own
// text in, two letters each, such as "es" and "ES".
static void golib_language(char* language, char* country) {
	AConfiguration* config = AConfiguration_new();
	AConfiguration_fromAssetManager(config, GetAndroidApp()->activity->assetManager);
	AConfiguration_getLanguage(config, language);
	AConfiguration_getCountry(config, country);
	AConfiguration_delete(config);
}

static const char* golib_data_folder(void) {
	return GetAndroidApp()->activity->internalDataPath;
}

// golib_finish closes the activity and waits until Android has taken it
// down, answering its events meanwhile, as raylib does when its main returns.
static void golib_finish(void) {
	struct golib_app* app = GetAndroidApp();
	ANativeActivity_finish(app->activity);
	while (!app->destroyRequested) {
		int events;
		struct golib_poll_source* source = NULL;
		if (ALooper_pollOnce(-1, NULL, &events, (void**)&source) >= 0 && source != NULL) {
			source->process(app, source);
		}
	}
}

static void golib_log(int priority, const char* text) {
	__android_log_write(priority, "GoLib", text);
}
*/
import "C"

import (
	"bufio"
	"log"
	"os"
	"strings"
	"sync/atomic"
	"unsafe"

	rl "github.com/gen2brain/raylib-go/raylib"
)

// What the raylib backend does on Android, where the desktop does otherwise in
// raylib_desktop.go and raylib_other.go.

// mainMain is the game's main function. On Android a game is a library that
// Android's NativeActivity loads, not a program it starts, so its main is
// never called the usual way: raylib calls the function SetMain gave it on the
// thread it made for the game, and that function is this one.
//
//go:linkname mainMain main.main
func mainMain()

func init() {
	// A game's log and what it prints go to Android's log, which golib
	// android shows, as golib run shows the console. Panics already do.
	log.SetOutput(logWriter{})
	toLog(&os.Stdout, C.ANDROID_LOG_INFO)
	toLog(&os.Stderr, C.ANDROID_LOG_ERROR)
	rl.SetMain(runGame)
}

// gameStarted is whether the game's main has started in this process.
var gameStarted atomic.Bool

// runGame runs the game's main, and when it returns closes the activity and
// ends the process. Android keeps the process of a closed app for a while and
// would start the game in it again the next time it opens, with what the last
// run left in its variables.
func runGame() {
	if !gameStarted.CompareAndSwap(false, true) {
		// A second activity in the same process, which the manifest's
		// singleTask should never let Android make: the game's main can't run
		// twice, so this one ends the process rather than crash in raylib.
		log.Print("golib: Android started the game a second time in the same process; it ends")
		os.Exit(0)
	}
	mainMain()
	C.golib_finish()
	os.Exit(0)
}

// logWriter writes to Android's log, a line at a time, as it is written: a
// log.Fatal reaches the log before the process ends.
type logWriter struct{}

func (logWriter) Write(text []byte) (int, error) {
	writeLog(C.ANDROID_LOG_INFO, string(text))
	return len(text), nil
}

func writeLog(priority C.int, text string) {
	for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		line := C.CString(line)
		C.golib_log(priority, line)
		C.free(unsafe.Pointer(line))
	}
}

// toLog sends what is written to file, such as os.Stdout, to Android's log.
func toLog(file **os.File, priority C.int) {
	reader, writer, err := os.Pipe()
	if err != nil {
		return
	}
	*file = writer
	go func() {
		lines := bufio.NewScanner(reader)
		for lines.Scan() {
			writeLog(priority, lines.Text())
		}
	}()
}

// EscapeIsBack reports whether KeyEscape is also a phone's back button, which
// on Android it is: the button, or the gesture from a side of the screen, is
// how players leave a screen there, as Esc is on a computer.
const EscapeIsBack = true

// backPressed is whether the back button was pressed in the input raylib read
// as the last frame ended.
var backPressed bool

// inputRead takes the back button's presses that raylib's input came with,
// after waiting, if Android has taken the window away, until it gives it back.
func inputRead() {
	C.golib_listen()
	C.golib_wait_for_window()
	backPressed = C.golib_take_back_presses() > 0
}

// IsKeyDown reports whether a key is held down now, the back button as Esc,
// held for at least the frame it was pressed in.
func IsKeyDown(key int32) bool {
	return rl.IsKeyDown(key) || key == rl.KeyEscape && (backPressed || rl.IsKeyDown(rl.KeyBack))
}

// IsKeyPressed reports whether a key went down since the last frame, the back
// button as Esc.
func IsKeyPressed(key int32) bool {
	return rl.IsKeyPressed(key) || key == rl.KeyEscape && backPressed
}

// A phone has no mouse: raylib moves its mouse with the first finger and holds
// its left button while one is down, but package golib does that itself from
// TouchPoints, oldest finger first, and a mouse that moved would tell it the
// player had put the fingers away. So the mouse's buttons are never down, it
// never moves on its own, and it stays where the last finger was.

// pointerX and pointerY are where the mouse is: where the last finger was.
var pointerX, pointerY float32

// IsMouseDown is always false: see above.
func IsMouseDown(button int32) bool {
	return false
}

// IsMousePressed is always false: see above.
func IsMousePressed(button int32) bool {
	return false
}

// MousePosition returns where the last finger was, in window pixels. It
// changes only while a finger is down, or when one tapped since the last
// frame, so that lifting the fingers isn't taken for a mouse moving.
func MousePosition() (x, y float32) {
	C.golib_listen()
	if rl.GetTouchPointCount() > 0 {
		position := rl.GetTouchPosition(0)
		pointerX, pointerY = position.X, position.Y
	} else if n := C.golib_landings(); n > 0 {
		var pointer C.int32_t
		var x, y C.float
		C.golib_landing(n-1, &pointer, &x, &y)
		pointerX, pointerY = float32(x), float32(y)
	}
	return pointerX, pointerY
}

// MouseMovement is always nothing: a finger moving is not a mouse moving.
func MouseMovement() (x, y float32) {
	return 0, 0
}

// MouseInWindow is always true: the game fills the screen.
func MouseInWindow() bool {
	return true
}

// MouseWheel is always nothing: a phone has no wheel.
func MouseWheel() float32 {
	return 0
}

// fingers numbers the fingers from frame to frame.
var (
	fingers       fingerTracker
	fingersDown   []rawFinger
	fingersLanded []rawFinger
)

// TouchPoints returns the fingers on the screen now, oldest first, in window
// pixels. A finger that landed and lifted between two frames is in the list
// once, so a quick tap is never lost.
func TouchPoints() []TouchPoint {
	C.golib_listen()
	down := fingersDown[:0]
	for i := range rl.GetTouchPointCount() {
		position := rl.GetTouchPosition(i)
		down = append(down, rawFinger{pointer: rl.GetTouchPointId(i), x: position.X, y: position.Y})
	}
	landed := fingersLanded[:0]
	for i := range C.golib_landings() {
		var pointer C.int32_t
		var x, y C.float
		C.golib_landing(i, &pointer, &x, &y)
		landed = append(landed, rawFinger{pointer: int32(pointer), x: float32(x), y: float32(y)})
	}
	C.golib_forget_landings()
	fingersDown, fingersLanded = down, landed
	return fingers.frame(down, landed)
}

// TouchScreen reports whether a finger is how this machine is pointed at,
// which on a phone or a tablet it is.
func TouchScreen() bool {
	return true
}

// The accelerometer, from the first call to Tilt: whether it has started, the
// phone has one, and how far the display is turned, asked again every
// tiltRotationEvery reads since the player can turn the phone over.
var (
	tiltStarted, tiltAvailable bool
	tiltRotation, tiltReads    int
)

const tiltRotationEvery = 30

// Tilt returns the pull of gravity along the screen, x to the right and y
// down, from -1 to 1, and whether the phone has an accelerometer. The first
// call starts it, so a game that never asks never runs it.
func Tilt() (x, y float32, ok bool) {
	if !tiltStarted {
		tiltStarted = true
		tiltAvailable = C.golib_tilt_start() != 0
	}
	if !tiltAvailable {
		return 0, 0, false
	}
	if tiltReads%tiltRotationEvery == 0 {
		if r := int(C.golib_rotation()); r >= 0 {
			tiltRotation = r
		}
	}
	tiltReads++
	var ax, ay C.float
	C.golib_tilt_read(&ax, &ay)
	x, y = screenTilt(float32(ax), float32(ay), tiltRotation)
	return x, y, true
}

// windowRequest turns the screen the way the game's shape asks, upright for a
// screen taller than it is wide and on its side for any other, hides the
// system's bars, and returns the size OpenWindow asks raylib for: 0 by 0, for
// the whole screen, which package golib then scales the game's screen into as
// it does a window on the desktop. Android turns the screen before raylib
// measures it, as the window opens, when the phone is held the game's way;
// when it isn't, MeasureWindow follows the window as it turns.
func windowRequest(width, height int) (int, int) {
	const sensorLandscape, sensorPortrait = 6, 7
	orientation := sensorLandscape
	if height > width {
		orientation = sensorPortrait
	}
	if C.golib_orientation(C.int(orientation)) != 0 {
		log.Print("golib: Android didn't turn the screen as the game asked")
	}
	if C.golib_immersive() != 0 {
		log.Print("golib: Android didn't hide its bars")
	}
	return 0, 0
}

// gpuShader returns a 3D shader's source as OpenGL ES 3 compiles it: as
// ESShader turns it, with every sampler and whole number in high precision,
// since GLSL ES leaves shadow samplers with none and gives the others less on
// a phone, where a low-precision sampler cuts the light of an HDR picture.
func gpuShader(source string) string {
	es := ESShader(source)
	const more = "precision highp int;\nprecision highp sampler2D;\nprecision highp samplerCube;\nprecision highp sampler2DShadow;\n"
	return strings.Replace(es, "precision highp float;\n", "precision highp float;\n"+more, 1)
}

// platformShader returns a shader's source as OpenGL ES 3 compiles it.
func platformShader(source string) string {
	return ESShader(source)
}

// attachLowPass does nothing on Android yet: raylib-go has no way to run Go on
// the sound device's thread there.
func attachLowPass(stream rl.AudioStream, filter *lowPass) {}

// SaveFolder is the folder Android gives the app for its own files, which
// nothing else can read and which goes when the app is uninstalled.
func SaveFolder() string {
	return C.GoString(C.golib_data_folder())
}

// SystemLanguages returns the language Android shows its own text in, such
// as "es-ES". Android gives apps without Java code only the first of the
// player's languages.
func SystemLanguages() []string {
	var language, country [3]C.char
	C.golib_language(&language[0], &country[0])
	tag := C.GoString(&language[0])
	if tag == "" {
		return nil
	}
	if region := C.GoString(&country[0]); region != "" {
		tag += "-" + region
	}
	return []string{tag}
}

// The window's size as MeasureWindow last measured it, which WindowSize and
// FramebufferSize report instead of raylib's: raylib measures the window only
// as it opens, and a phone that turns to the game's way after that, as one
// lying on its side as an upright game starts does, gives the game a window
// of another shape. 0 by 0 until the first frame.
var phoneWidth, phoneHeight int

// MeasureWindow measures the window, which Run calls at the start of every
// frame, and lets its buffers follow its size (see golib_follow_window).
func MeasureWindow() {
	var width, height C.int
	C.golib_follow_window(&width, &height)
	if width > 0 && height > 0 {
		phoneWidth, phoneHeight = int(width), int(height)
	}
}

// phoneWindow returns the window's size as MeasureWindow measured it, and
// false before it did.
func phoneWindow() (width, height int, ok bool) {
	return phoneWidth, phoneHeight, phoneWidth > 0
}

// followPhoneWindow makes the drawing that follows, on the window, fill the
// window's size as MeasureWindow measured it, where raylib keeps the size the
// window had as it opened and sets it again after every target. BeginFrame
// and EndTarget call it.
func followPhoneWindow() {
	width, height, ok := phoneWindow()
	if !ok || width == rl.GetRenderWidth() && height == rl.GetRenderHeight() {
		return // raylib's own size is the window's
	}
	rl.DrawRenderBatchActive()
	rl.Viewport(0, 0, int32(width), int32(height))
	rl.SetFramebufferWidth(int32(width))
	rl.SetFramebufferHeight(int32(height))
	rl.MatrixMode(rlProjection)
	rl.LoadIdentity()
	rl.Ortho(0, float64(width), float64(height), 0, 0, 1)
	rl.MatrixMode(rlModelview)
	rl.LoadIdentity()
}

// HasSystemFullscreen reports true: a game on a phone is always fullscreen,
// and SetSystemFullscreen leaves it so.
func HasSystemFullscreen() bool {
	return true
}

// SetSystemFullscreen does nothing: see HasSystemFullscreen.
func SetSystemFullscreen(on bool) {}

// InSystemFullscreen is false: no system slides a phone's screen into or out
// of fullscreen while golib waits.
func InSystemFullscreen() bool {
	return false
}

// joinEveryDesktop is nothing here: a phone has no desktops.
func joinEveryDesktop(on bool) {}

// dropWindowShadow is nothing here: a phone's screen has no window shadow.
func dropWindowShadow() {}

// SetAppIcon is nothing here: the APK carries the icon.
func SetAppIcon(png []byte) {}

// DisplayScale is 1: raylib measures the screen in its own pixels.
func DisplayScale() float32 {
	return 1
}

// FullscreenExtraHeight is 0: there is no window to make taller.
func FullscreenExtraHeight() int {
	return 0
}

// FullscreenLost is always false: see HasSystemFullscreen.
func FullscreenLost() bool {
	return false
}

// AskForPowerfulGraphicsCard does nothing: a phone has one graphics card.
func AskForPowerfulGraphicsCard() (opened func()) {
	return func() {}
}

// A phone has one screen, the one the game fills: raylib knows no monitors on
// Android, and says so each time it is asked.

// MonitorBounds returns the screen's size, at 0, 0.
func MonitorBounds() (x, y, width, height int) {
	width, height = phoneScreen()
	return 0, 0, width, height
}

// MonitorCount is 1: the phone's screen.
func MonitorCount() int {
	return 1
}

// Monitor returns the phone's screen, with no name, and 60 frames a second,
// which raylib can't ask Android for.
func Monitor(i int) (name string, x, y, width, height, refresh int) {
	width, height = phoneScreen()
	return "", 0, 0, width, height, 60
}

// CurrentMonitor is 0, the phone's screen.
func CurrentMonitor() int {
	return 0
}

// OpenURL opens url, a web page or a mail to write, in the app the player
// opens such links with, which comes over the game: the game waits, silent,
// until the player is back. A phone with no such app says so in the log.
func OpenURL(url string) {
	text := C.CString(url)
	defer C.free(unsafe.Pointer(text))
	if C.golib_open_url(text) != 0 {
		log.Printf("golib: no app on this phone opens %s", url)
	}
}

// SetWindowSize does nothing: on a phone the window is the screen.
func SetWindowSize(width, height int) {}

// SetWindowPosition does nothing: on a phone the window is the screen.
func SetWindowPosition(x, y int) {}

// glErrorsShown counts the OpenGL errors reportGLErrors has logged, which
// stops at ten, so a mistake made every frame doesn't fill the log.
var glErrorsShown int

// reportGLErrors logs the errors OpenGL ES has gathered since the last call,
// the first ten, with what GoLib had just done: OpenGL ES refuses some of
// what desktop OpenGL takes, and an effect it refuses goes missing silently.
func reportGLErrors(after string) {
	if glErrorsShown >= 10 {
		return
	}
	getError := uintptr(rl.GetProcAddress("glGetError"))
	if getError == 0 {
		return
	}
	for range 10 {
		code := glCall(getError)
		if code == 0 {
			return
		}
		log.Printf("golib: OpenGL ES error 0x%04x after %s", code, after)
		if glErrorsShown++; glErrorsShown >= 10 {
			log.Print("golib: no more OpenGL ES errors will be shown")
			return
		}
	}
}

// checkFramebuffer logs it when the framebuffer bound, what GoLib has just
// made, isn't complete: OpenGL ES draws nothing into one, and says so only
// here.
func checkFramebuffer(what string) {
	status := uintptr(rl.GetProcAddress("glCheckFramebufferStatus"))
	if status == 0 {
		return
	}
	const framebuffer, complete = 0x8D40, 0x8CD5
	if code := glCall(status, framebuffer); code != complete {
		log.Printf("golib: OpenGL ES can't draw into %s (status 0x%04x)", what, code)
	}
}

// phoneScreen returns the size of the phone's screen, which the game fills.
func phoneScreen() (width, height int) {
	return WindowSize()
}
