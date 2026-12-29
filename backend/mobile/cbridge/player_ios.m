//go:build ios && cgo && drive_cgo

#import <UIKit/UIKit.h>
#import <AVKit/AVKit.h>
#import <AVFoundation/AVFoundation.h>
#import <CoreMedia/CoreMedia.h>
#import <objc/message.h>
#import <dlfcn.h>
#import <math.h>

extern void DrivePlayerProgress(const char *, long long, long long, int);

// Load MobileVLCKit.framework lazily via dlopen so zero extra memory is spent
// before playback and builds without MobileVLCKit still compile cleanly.
static BOOL ensureMobileVLCKitLoaded(void) {
    static BOOL attempted = NO;
    static BOOL loaded = NO;
    if (attempted) return loaded;
    attempted = YES;
    if (NSClassFromString(@"VLCMediaPlayer") != Nil) {
        loaded = YES;
        return YES;
    }
    NSMutableArray<NSString *> *candidates = [NSMutableArray array];
    NSString *bundlePath = NSBundle.mainBundle.bundlePath;
    if (bundlePath.length > 0) {
        [candidates addObject:[bundlePath stringByAppendingPathComponent:@"Frameworks/MobileVLCKit.framework/MobileVLCKit"]];
    }
    Dl_info info;
    if (dladdr((const void *)ensureMobileVLCKitLoaded, &info) && info.dli_fname) {
        NSString *enginePath = [NSString stringWithUTF8String:info.dli_fname];
        // DriveEngine sits at .../Frameworks/DriveEngine.framework/DriveEngine
        NSString *frameworksDir = [[enginePath stringByDeletingLastPathComponent] stringByDeletingLastPathComponent];
        if (frameworksDir.length > 0) {
            [candidates addObject:[frameworksDir stringByAppendingPathComponent:@"MobileVLCKit.framework/MobileVLCKit"]];
        }
    }
    for (NSString *path in candidates) {
        if (![NSFileManager.defaultManager fileExistsAtPath:path]) continue;
        if (dlopen(path.UTF8String, RTLD_NOW | RTLD_LOCAL) != NULL &&
            NSClassFromString(@"VLCMediaPlayer") != Nil) {
            loaded = YES;
            return YES;
        }
    }
    return NO;
}

@interface DriveVLCPlayerViewController : UIViewController
@property (nonatomic, retain) NSURL *mediaURL;
@property (nonatomic, assign) long long startMs;
@property (nonatomic, retain) id vlcPlayer;
@property (nonatomic, retain) UIView *videoSurface;
@property (nonatomic, retain) UIView *controlsOverlay;
@property (nonatomic, retain) UISlider *progressSlider;
@property (nonatomic, retain) UILabel *timeLabel;
@property (nonatomic, retain) UIButton *playPauseButton;
@property (nonatomic, retain) NSTimer *pollTimer;
@property (nonatomic, assign) BOOL seeking;
@property (nonatomic, assign) BOOL appliedStartSeek;
@property (nonatomic, assign) BOOL finishedReported;
@end

@implementation DriveVLCPlayerViewController

#if !__has_feature(objc_arc)
- (void)dealloc {
    [_pollTimer invalidate];
    [_pollTimer release];
    [_vlcPlayer release];
    [_mediaURL release];
    [_videoSurface release];
    [_controlsOverlay release];
    [_progressSlider release];
    [_timeLabel release];
    [_playPauseButton release];
    [super dealloc];
}
#endif

- (void)viewDidLoad {
    [super viewDidLoad];
    self.view.backgroundColor = UIColor.blackColor;

    UIView *surface = [[UIView alloc] initWithFrame:self.view.bounds];
    surface.autoresizingMask = UIViewAutoresizingFlexibleWidth | UIViewAutoresizingFlexibleHeight;
    surface.backgroundColor = UIColor.blackColor;
    [self.view addSubview:surface];
    self.videoSurface = surface;
#if !__has_feature(objc_arc)
    [surface release];
#endif

    UITapGestureRecognizer *tap = [[UITapGestureRecognizer alloc] initWithTarget:self action:@selector(toggleControls)];
    [self.view addGestureRecognizer:tap];
#if !__has_feature(objc_arc)
    [tap release];
#endif

    UIView *overlay = [[UIView alloc] initWithFrame:self.view.bounds];
    overlay.autoresizingMask = UIViewAutoresizingFlexibleWidth | UIViewAutoresizingFlexibleHeight;
    overlay.backgroundColor = [UIColor colorWithWhite:0.0 alpha:0.25];
    [self.view addSubview:overlay];
    self.controlsOverlay = overlay;
#if !__has_feature(objc_arc)
    [overlay release];
#endif

    UIButton *closeBtn = [UIButton buttonWithType:UIButtonTypeSystem];
    closeBtn.translatesAutoresizingMaskIntoConstraints = NO;
    [closeBtn setTitle:@"关闭 (VLC)" forState:UIControlStateNormal];
    [closeBtn setTitleColor:UIColor.whiteColor forState:UIControlStateNormal];
    closeBtn.backgroundColor = [UIColor colorWithWhite:0.0 alpha:0.6];
    closeBtn.layer.cornerRadius = 14;
    closeBtn.contentEdgeInsets = UIEdgeInsetsMake(6, 12, 6, 12);
    [closeBtn addTarget:self action:@selector(handleClose) forControlEvents:UIControlEventTouchUpInside];
    [self.controlsOverlay addSubview:closeBtn];

    UIStackView *bottomBar = [[UIStackView alloc] init];
    bottomBar.translatesAutoresizingMaskIntoConstraints = NO;
    bottomBar.axis = UILayoutConstraintAxisVertical;
    bottomBar.spacing = 8;
    bottomBar.backgroundColor = [UIColor colorWithWhite:0.0 alpha:0.65];
    bottomBar.layer.cornerRadius = 12;
    bottomBar.layoutMargins = UIEdgeInsetsMake(10, 14, 10, 14);
    bottomBar.layoutMarginsRelativeArrangement = YES;
    [self.controlsOverlay addSubview:bottomBar];

    UISlider *slider = [[UISlider alloc] init];
    slider.minimumValue = 0.0f;
    slider.maximumValue = 1.0f;
    slider.minimumTrackTintColor = UIColor.whiteColor;
    [slider addTarget:self action:@selector(sliderTouchDown) forControlEvents:UIControlEventTouchDown];
    [slider addTarget:self action:@selector(sliderTouchUp) forControlEvents:UIControlEventTouchUpInside | UIControlEventTouchUpOutside | UIControlEventTouchCancel];
    [bottomBar addArrangedSubview:slider];
    self.progressSlider = slider;
#if !__has_feature(objc_arc)
    [slider release];
#endif

    UIStackView *row = [[UIStackView alloc] init];
    row.axis = UILayoutConstraintAxisHorizontal;
    row.alignment = UIStackViewAlignmentCenter;
    row.distribution = UIStackViewDistributionEqualSpacing;

    UIButton *backBtn = [UIButton buttonWithType:UIButtonTypeSystem];
    [backBtn setTitle:@"-10s" forState:UIControlStateNormal];
    [backBtn setTitleColor:UIColor.whiteColor forState:UIControlStateNormal];
    [backBtn addTarget:self action:@selector(jumpBack) forControlEvents:UIControlEventTouchUpInside];

    UIButton *playBtn = [UIButton buttonWithType:UIButtonTypeSystem];
    [playBtn setTitle:@"暂停" forState:UIControlStateNormal];
    [playBtn setTitleColor:UIColor.whiteColor forState:UIControlStateNormal];
    [playBtn addTarget:self action:@selector(togglePlayPause) forControlEvents:UIControlEventTouchUpInside];
    self.playPauseButton = playBtn;

    UIButton *fwdBtn = [UIButton buttonWithType:UIButtonTypeSystem];
    [fwdBtn setTitle:@"+10s" forState:UIControlStateNormal];
    [fwdBtn setTitleColor:UIColor.whiteColor forState:UIControlStateNormal];
    [fwdBtn addTarget:self action:@selector(jumpForward) forControlEvents:UIControlEventTouchUpInside];

    UILabel *label = [[UILabel alloc] init];
    label.textColor = UIColor.whiteColor;
    label.font = [UIFont monospacedDigitSystemFontOfSize:12 weight:UIFontWeightMedium];
    label.text = @"00:00 / 00:00";
    self.timeLabel = label;

    [row addArrangedSubview:backBtn];
    [row addArrangedSubview:playBtn];
    [row addArrangedSubview:fwdBtn];
    [row addArrangedSubview:label];
    [bottomBar addArrangedSubview:row];
#if !__has_feature(objc_arc)
    [label release];
    [row release];
    [bottomBar release];
#endif

    UILayoutGuide *safe = self.view.safeAreaLayoutGuide;
    [NSLayoutConstraint activateConstraints:@[
        [closeBtn.topAnchor constraintEqualToAnchor:safe.topAnchor constant:12],
        [closeBtn.trailingAnchor constraintEqualToAnchor:safe.trailingAnchor constant:-14],
        [bottomBar.leadingAnchor constraintEqualToAnchor:safe.leadingAnchor constant:14],
        [bottomBar.trailingAnchor constraintEqualToAnchor:safe.trailingAnchor constant:-14],
        [bottomBar.bottomAnchor constraintEqualToAnchor:safe.bottomAnchor constant:-14],
    ]];

    Class playerCls = NSClassFromString(@"VLCMediaPlayer");
    Class mediaCls = NSClassFromString(@"VLCMedia");
    if (!playerCls || !mediaCls) {
        [self finishWithCode:3];
        return;
    }
    id player = [[playerCls alloc] init];
    id media = ((id (*)(id, SEL, NSURL *))objc_msgSend)(mediaCls, sel_registerName("mediaWithURL:"), self.mediaURL);
    SEL addOpt = sel_registerName("addOption:");
    if ([media respondsToSelector:addOpt]) {
        ((void (*)(id, SEL, NSString *))objc_msgSend)(media, addOpt, @":network-caching=1500");
    }
    [player setValue:self.videoSurface forKey:@"drawable"];
    [player setValue:media forKey:@"media"];
    self.vlcPlayer = player;
#if !__has_feature(objc_arc)
    [player release];
#endif
    ((void (*)(id, SEL))objc_msgSend)(self.vlcPlayer, sel_registerName("play"));

    self.pollTimer = [NSTimer scheduledTimerWithTimeInterval:0.8 target:self selector:@selector(pollState) userInfo:nil repeats:YES];
}

- (NSString *)formatSeconds:(long long)ms {
    long long total = ms > 0 ? ms / 1000 : 0;
    long long h = total / 3600;
    long long m = (total / 60) % 60;
    long long s = total % 60;
    if (h > 0) return [NSString stringWithFormat:@"%02lld:%02lld:%02lld", h, m, s];
    return [NSString stringWithFormat:@"%02lld:%02lld", m, s];
}

- (void)pollState {
    if (!self.vlcPlayer) return;
    id timeObj = [self.vlcPlayer valueForKey:@"time"];
    id mediaObj = [self.vlcPlayer valueForKey:@"media"];
    id lengthObj = mediaObj ? [mediaObj valueForKey:@"length"] : nil;
    long long posMs = timeObj ? [[timeObj valueForKey:@"intValue"] longLongValue] : -1;
    long long durMs = lengthObj ? [[lengthObj valueForKey:@"intValue"] longLongValue] : 0;
    BOOL playing = [[self.vlcPlayer valueForKey:@"isPlaying"] boolValue];
    NSInteger state = [[self.vlcPlayer valueForKey:@"state"] integerValue];

    if (!self.appliedStartSeek && self.startMs > 0 && playing && durMs > self.startMs) {
        self.appliedStartSeek = YES;
        float ratio = (float)((double)self.startMs / (double)durMs);
        ((void (*)(id, SEL, float))objc_msgSend)(self.vlcPlayer, sel_registerName("setPosition:"), ratio);
    }

    [self.playPauseButton setTitle:(playing ? @"暂停" : @"播放") forState:UIControlStateNormal];
    if (!self.seeking && durMs > 0 && posMs >= 0) {
        self.progressSlider.value = (float)((double)posMs / (double)durMs);
    }
    self.timeLabel.text = [NSString stringWithFormat:@"%@ / %@", [self formatSeconds:posMs], [self formatSeconds:durMs]];

    // VLCMediaPlayerState: Ended=5, Error=6 (VLCKit 3.x)
    if (state == 5) {
        [self finishWithCode:2];
        return;
    }
    if (state == 6) {
        [self finishWithCode:3];
        return;
    }
    DrivePlayerProgress(self.mediaURL.absoluteString.UTF8String, posMs, durMs, 0);
}

- (void)toggleControls {
    self.controlsOverlay.hidden = !self.controlsOverlay.hidden;
}

- (void)sliderTouchDown { self.seeking = YES; }

- (void)sliderTouchUp {
    self.seeking = NO;
    if (self.vlcPlayer) {
        ((void (*)(id, SEL, float))objc_msgSend)(self.vlcPlayer, sel_registerName("setPosition:"), self.progressSlider.value);
    }
}

- (void)jumpBack {
    if (self.vlcPlayer) {
        ((void (*)(id, SEL, int))objc_msgSend)(self.vlcPlayer, sel_registerName("jumpBackward:"), 10);
    }
}

- (void)jumpForward {
    if (self.vlcPlayer) {
        ((void (*)(id, SEL, int))objc_msgSend)(self.vlcPlayer, sel_registerName("jumpForward:"), 10);
    }
}

- (void)togglePlayPause {
    if (!self.vlcPlayer) return;
    BOOL playing = [[self.vlcPlayer valueForKey:@"isPlaying"] boolValue];
    ((void (*)(id, SEL))objc_msgSend)(self.vlcPlayer, sel_registerName(playing ? "pause" : "play"));
}

- (void)handleClose {
    [self finishWithCode:1];
}

- (void)finishWithCode:(int)code {
    if (self.finishedReported) return;
    self.finishedReported = YES;
    [self.pollTimer invalidate];
    self.pollTimer = nil;
    long long posMs = -1, durMs = 0;
    if (self.vlcPlayer) {
        id timeObj = [self.vlcPlayer valueForKey:@"time"];
        id mediaObj = [self.vlcPlayer valueForKey:@"media"];
        id lengthObj = mediaObj ? [mediaObj valueForKey:@"length"] : nil;
        if (timeObj) posMs = [[timeObj valueForKey:@"intValue"] longLongValue];
        if (lengthObj) durMs = [[lengthObj valueForKey:@"intValue"] longLongValue];
        ((void (*)(id, SEL))objc_msgSend)(self.vlcPlayer, sel_registerName("stop"));
        [self.vlcPlayer setValue:nil forKey:@"drawable"];
        [self.vlcPlayer setValue:nil forKey:@"media"];
        self.vlcPlayer = nil;
    }
    DrivePlayerProgress(self.mediaURL.absoluteString.UTF8String, posMs, durMs, code);
    if (self.presentingViewController) {
        [self dismissViewControllerAnimated:YES completion:nil];
    }
}

- (void)viewDidDisappear:(BOOL)animated {
    [super viewDidDisappear:animated];
    if (self.isBeingDismissed) {
        [self finishWithCode:1];
    }
}

@end

static void presentVLCFallback(UIViewController *presenter, NSURL *url, long long ms) {
    if (!presenter || !ensureMobileVLCKitLoaded()) {
        DrivePlayerProgress(url.absoluteString.UTF8String, -1, 0, 3);
        return;
    }
    DriveVLCPlayerViewController *vc = [[DriveVLCPlayerViewController alloc] init];
    vc.modalPresentationStyle = UIModalPresentationFullScreen;
    vc.mediaURL = url;
    vc.startMs = ms;
    [presenter presentViewController:vc animated:YES completion:nil];
#if !__has_feature(objc_arc)
    [vc release];
#endif
}

static void observePlayback(AVPlayerViewController *screen, UIViewController *presenter, NSURL *url, long long startMs) {
    __block BOOL ended = NO;
    AVPlayerItem *item = screen.player.currentItem;
    NSNotificationCenter *center = NSNotificationCenter.defaultCenter;
    id observer = [center addObserverForName:AVPlayerItemDidPlayToEndTimeNotification
        object:item queue:NSOperationQueue.mainQueue usingBlock:^(NSNotification *note) {
            ended = YES;
        }];
    [NSTimer scheduledTimerWithTimeInterval:0.8 repeats:YES block:^(NSTimer *timer) {
        int end = (screen.presentingViewController == nil || screen.isBeingDismissed) ? 1 : 0;
        if (ended) end = 2;
        if (item.status == AVPlayerItemStatusFailed) end = 3;
        double pos = CMTimeGetSeconds(item.currentTime);
        double length = CMTimeGetSeconds(item.duration);
        long long posMs = isfinite(pos) ? llround(pos * 1000) : startMs;
        long long durMs = isfinite(length) ? llround(length * 1000) : 0;
        if (end == 3 && ensureMobileVLCKitLoaded() && screen.presentingViewController) {
            // Seamlessly hand off MKV/FLV/AVI/DTS/ASS streams to MobileVLCKit.
            [timer invalidate];
            [center removeObserver:observer];
            [screen.player pause];
            UIViewController *host = screen.presentingViewController ? screen.presentingViewController : presenter;
            [screen dismissViewControllerAnimated:NO completion:^{
                presentVLCFallback(host, url, posMs > 0 ? posMs : startMs);
            }];
            return;
        }
        DrivePlayerProgress(url.absoluteString.UTF8String,
            isfinite(pos) ? llround(pos * 1000) : -1,
            durMs, end);
        if (end) {
            [timer invalidate];
            [center removeObserver:observer];
            [screen.player pause];
            if (end > 1 && screen.presentingViewController)
                [screen dismissViewControllerAnimated:YES completion:nil];
        }
    }];
}

int drivePresent(const char *address, long long ms) {
    @autoreleasepool {
        NSURL *url = [NSURL URLWithString:[NSString stringWithUTF8String:address]];
        if (!url) return 0;
        dispatch_async(dispatch_get_main_queue(), ^{
            for (UIScene *scene in UIApplication.sharedApplication.connectedScenes) {
                if (![scene isKindOfClass:UIWindowScene.class] ||
                    scene.activationState != UISceneActivationStateForegroundActive) continue;
                for (UIWindow *window in ((UIWindowScene *)scene).windows) {
                    if (!window.isKeyWindow || !window.rootViewController) continue;
                    UIViewController *top = window.rootViewController;
                    while (top.presentedViewController) top = top.presentedViewController;
                    AVPlayerViewController *screen = [[AVPlayerViewController alloc] init];
                    screen.modalPresentationStyle = UIModalPresentationFullScreen;
                    screen.player = [AVPlayer playerWithURL:url];
                    if (ms > 0) [screen.player seekToTime:CMTimeMake(ms, 1000)];
                    [top presentViewController:screen animated:YES completion:^{
                        observePlayback(screen, top, url, ms);
                        [screen.player play];
                    }];
#if !__has_feature(objc_arc)
                    [screen release];
#endif
                    return;
                }
            }
            DrivePlayerProgress(url.absoluteString.UTF8String, -1, 0, 3);
        });
        return 1;
    }
}
