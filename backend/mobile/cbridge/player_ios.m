//go:build ios && cgo && drive_cgo

#import <UIKit/UIKit.h>
#import <AVKit/AVKit.h>
#import <AVFoundation/AVFoundation.h>
#import <CoreMedia/CoreMedia.h>

#include <math.h>

extern void DrivePlayerProgress(const char *, long long, long long, int);

static void observePlayback(AVPlayerViewController *screen, NSURL *url) {
    __block BOOL ended = NO;
    AVPlayerItem *item = screen.player.currentItem;
    NSNotificationCenter *center = NSNotificationCenter.defaultCenter;
    id observer = [center addObserverForName:AVPlayerItemDidPlayToEndTimeNotification
        object:item queue:NSOperationQueue.mainQueue usingBlock:^(NSNotification *note) {
            ended = YES;
        }];
    [NSTimer scheduledTimerWithTimeInterval:1.0 repeats:YES block:^(NSTimer *timer) {
        int end = (screen.presentingViewController == nil || screen.isBeingDismissed) ? 1 : 0;
        if (ended) end = 2;
        if (item.status == AVPlayerItemStatusFailed) end = 3;
        double pos = CMTimeGetSeconds(item.currentTime);
        double length = CMTimeGetSeconds(item.duration);
        DrivePlayerProgress(url.absoluteString.UTF8String,
            isfinite(pos) ? llround(pos * 1000) : -1,
            isfinite(length) ? llround(length * 1000) : 0, end);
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
                        observePlayback(screen, url);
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
