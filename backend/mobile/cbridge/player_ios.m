//go:build ios && cgo && drive_cgo

#import <UIKit/UIKit.h>
#import <AVKit/AVKit.h>
#import <AVFoundation/AVFoundation.h>
#import <CoreMedia/CoreMedia.h>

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
                        [screen.player play];
                    }];
#if !__has_feature(objc_arc)
                    [screen release];
#endif
                    return;
                }
            }
        });
        return 1;
    }
}
