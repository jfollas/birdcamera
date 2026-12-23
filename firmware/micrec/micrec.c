/* Records the microphone from the moment /config is mounted, about 1.2 s after boot. The agent is
 * on the SD card and starts a second or more later, so the sound waits for it in a pipe.
 *
 * micrec FIFO   write blocks to FIFO: 8 bytes "BIRDMIC1", int64 uptime in us at the end of the
 *               block, 640 samples (16 kHz, mono, int16). Little-endian, as is the reader.
 * micrec        print the level of the first 60 blocks, to see how the microphone settles.
 *
 * The gain stays at the driver's default, 16 of 31: a change takes effect after a random delay of up
 * to a second or more, in the middle of the sound. The agent raises the level instead.
 *
 * The ioctls and their layouts come from the vendor's libimp.so; see agent/mic/mic.go. */
#define _GNU_SOURCE
#include <fcntl.h>
#include <stdint.h>
#include <stdio.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/stat.h>
#include <time.h>
#include <unistd.h>

#define SET_PARAM 0x40085071
#define ENABLE 0x40045060
#define GET_STREAM 0x40145062
#define SAMPLES 640
#define SETTLE 8 /* blocks: the microphone thumps loudly for 0.25 s as it powers up */

static struct {
	char magic[8];
	int64_t us;
	int16_t x[SAMPLES];
} block = {.magic = {'B', 'I', 'R', 'D', 'M', 'I', 'C', '1'}};

static int64_t uptime_us(void)
{
	struct timespec t;
	clock_gettime(CLOCK_BOOTTIME, &t);
	return (int64_t)t.tv_sec * 1000000 + t.tv_nsec / 1000;
}

int main(int argc, char **argv)
{
	struct { uint32_t rate; uint16_t bits, channels; } format = {16000, 16, 1};
	int out = -1, fails = 0, n = 0;
	int mic = open("/dev/dsp", O_RDONLY | O_CLOEXEC);

	if (mic < 0 || ioctl(mic, SET_PARAM, &format) || ioctl(mic, ENABLE, 1)) {
		perror("micrec: microphone");
		return 1;
	}
	if (argc > 1) {
		mkfifo(argv[1], 0600);
		out = open(argv[1], O_RDWR | O_CLOEXEC); /* read-write: works with no reader yet */
		if (out < 0) {
			perror("micrec: pipe");
			return 1;
		}
		fcntl(out, F_SETPIPE_SZ, 256 * 1024); /* 8 s */
	}
	while (fails < 50) {
		uint32_t a[5] = {(uint32_t)(uintptr_t)block.x, sizeof block.x, 0, 0, 0};
		if (ioctl(mic, GET_STREAM, a) || a[1] != sizeof block.x) {
			fails++;
			usleep(20000);
			continue;
		}
		fails = 0;
		block.us = uptime_us();
		if (out >= 0) {
			if (n < SETTLE) {
				n++;
				continue;
			}
			/* Waits while the pipe is full. The times then show the reader what was lost. */
			if (write(out, &block, sizeof block) != sizeof block)
				return 1;
			continue;
		}
		int lo = 32767, hi = -32768;
		long sum = 0;
		for (int i = 0; i < SAMPLES; i++) {
			lo = block.x[i] < lo ? block.x[i] : lo;
			hi = block.x[i] > hi ? block.x[i] : hi;
			sum += block.x[i];
		}
		printf("%d ms: mean %ld, %d to %d\n", (int)(block.us / 1000), sum / SAMPLES, lo, hi);
		if (++n == 60)
			return 0;
	}
	fprintf(stderr, "micrec: no sound from the driver\n");
	return 1;
}
