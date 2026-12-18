// Objective-C helpers for the macOS Touch ID gate. Compiled without ARC, so
// objects are released by hand; the dispatch semaphore is left to the process
// (one tiny object per unlock attempt) rather than risking a bad release.
#import <Foundation/Foundation.h>
#import <LocalAuthentication/LocalAuthentication.h>
#import <dispatch/dispatch.h>

// Returns 1 when this Mac can evaluate Touch ID (biometrics enrolled and
// available), 0 otherwise.
int qv_biometric_available(void) {
    @autoreleasepool {
        LAContext *context = [[LAContext alloc] init];
        BOOL can = [context canEvaluatePolicy:LAPolicyDeviceOwnerAuthenticationWithBiometrics
                                        error:NULL];
        [context release];
        return can ? 1 : 0;
    }
}

// Returns 0 when authentication succeeded, 1 when the user cancelled or
// authentication failed, 2 when Touch ID is not available on this Mac.
int qv_biometric_authenticate(const char *reason) {
    @autoreleasepool {
        LAContext *context = [[LAContext alloc] init];
        NSError *policyError = nil;
        BOOL can = [context canEvaluatePolicy:LAPolicyDeviceOwnerAuthenticationWithBiometrics
                                        error:&policyError];
        if (!can) {
            [context release];
            return 2;
        }
        NSString *why = nil;
        if (reason != NULL) {
            why = [NSString stringWithUTF8String:reason];
        }
        if (why == nil) {
            why = @"";
        }
        dispatch_semaphore_t sem = dispatch_semaphore_create(0);
        __block BOOL succeeded = NO;
        [context evaluatePolicy:LAPolicyDeviceOwnerAuthenticationWithBiometrics
                localizedReason:why
                          reply:^(BOOL successFlag, NSError *authError) {
                              (void)authError;
                              succeeded = successFlag;
                              dispatch_semaphore_signal(sem);
                          }];
        dispatch_semaphore_wait(sem, DISPATCH_TIME_FOREVER);
        BOOL ok = succeeded;
        [context release];
        return ok ? 0 : 1;
    }
}
